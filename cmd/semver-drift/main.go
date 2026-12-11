// Command semver-drift measures incompatible API changes between releases of
// Go modules and checks whether an upgrade touches symbols a project uses.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/history"
	"github.com/SameerIndrayan/semver-drift/internal/impact"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/report"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/server"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"github.com/SameerIndrayan/semver-drift/internal/sumcheck"
	"github.com/SameerIndrayan/semver-drift/internal/usage"
	"golang.org/x/mod/semver"
)

const version = "1.0.0" // bump together with a new ## [x.y.z] heading in CHANGELOG.md

const usageText = `semver-drift: API drift between Go module releases

Usage:
  semver-drift diff [flags] <module> <old-version> <new-version>
  semver-drift history [flags] <module>
  semver-drift serve [flags]
  semver-drift usage [-json] [-tests] [dir]
  semver-drift impact [flags] <module>@<version> [dir]
  semver-drift watch -since TIME [flags]
  semver-drift version

Exit status of diff: 0 compatible, 1 incompatible changes, 3 unknown
(a release could not be downloaded or type-checked), 2 usage error.
history uses the same codes over all pairs of the module: 1 if any pair is
breaking, else 3 if any is unknown, else 0; 2 also when the release list
cannot be read.

Flags:
  -json          print the report as JSON
  -cache DIR     download and extraction cache (default: user cache dir)
  -proxy URL     module proxy (default https://proxy.golang.org)
  -timeout DUR   overall time limit (default 5m)
  -sumdb DB      checksum database every zip is verified against, in GOSUMDB
                 form: "sum.golang.org", "name+key [url]" or "off"
                 (default $GOSUMDB, else sum.golang.org). GONOSUMDB and
                 GOPRIVATE modules are not looked up. A zip whose hash does
                 not match, or that cannot be checked, makes the pair unknown.
  -store DIR     where each compatible or breaking report is kept as JSON
                 (default CACHE/reports; "off" analyses every time). A pair
                 found there is not analysed again; a damaged file is
                 analysed again and replaced. Unknown results are not kept.

Flags of history (besides the ones above):
  -jobs N        pairs analysed at the same time (default 4)
  -depsdev URL   deps.dev API for publication dates and the licence
                 (default https://api.deps.dev; "off" skips them)
  -timeout DUR   overall time limit (default 30m for history)

history reads the module's release list from the proxy (tagged releases
of this module path, without pre-releases, pseudo-versions and retracted
versions), analyses every consecutive pair, prints a timeline (or JSON
with -json) on stdout and one progress line per pair on stderr.

usage type-checks the module in dir (default ".") and lists every symbol
of another module it references, one line per place with file:line:col.
Promoted fields and methods, method values, generic instances and aliases
are resolved to the symbol that defines them. -tests also reads _test.go
files. Exit 0, or 3 when a package did not type-check (references from it
may be missing), 2 when the module cannot be loaded.

impact reads the version of <module> that dir/go.mod (default ".")
requires, diffs it against <version> like diff does (same -cache, -proxy,
-sumdb, -store and -timeout flags), lists every symbol of the module the
project uses like usage does (-tests to read _test.go files too), and
prints each file:line:col where a used symbol changes incompatibly (-json
for JSON). Exit 1 when a used symbol breaks, else 3 when the diff is
unknown or a package did not type-check, else 0; 2 on a usage error or
when go.mod does not require the module.

watch reads index.golang.org (every version the module proxy has seen,
oldest first) from -since on, keeps the modules of the sample and prints
the release pairs the sample does not have yet: new tagged releases paired
with the release before them, with the step and the index time. Pre-
releases, pseudo-versions, +incompatible and other majors are left out as
in history. A back port below the newest release splits a sample pair in
two; those pairs are listed too. Exit 0, or 2 on a usage error or when the
feed cannot be read.

Flags of watch:
  -since TIME    start of the feed, inclusive: RFC 3339, a date (midnight
                 UTC) or a duration back from now like 48h (required)
  -sample FILE   release-history sample (default data/sample/releases.json)
  -index URL     feed (default https://index.golang.org/index)
  -limit N       entries per page, at most 2000 (default 2000)
  -max-pages N   stop after N pages and say so (default 1000, 0 no cap)
  -timeout DUR   overall time limit (default 10m)
  -json          print JSON

Flags of serve:
  -addr ADDR     loopback address to listen on (default 127.0.0.1:7070)
  -sample FILE   release-history sample (default data/sample/releases.json)
  -origins LIST  comma-separated allowed origins
                 (default https://pkg.go.dev,chrome-extension://*)
  -projects LIST comma-separated directories /api/v1/impact may load a
                 project from (the project dir must be one of them or
                 inside one); empty, the default, turns impact off
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	switch args[0] {
	case "diff":
		return runDiff(args[1:], stdout, stderr)
	case "history":
		return runHistory(args[1:], stdout, stderr)
	case "serve":
		return runServe(args[1:], stderr)
	case "usage":
		return runUsage(args[1:], stdout, stderr)
	case "impact":
		return runImpact(args[1:], stdout, stderr)
	case "watch":
		return runWatch(args[1:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, "semver-drift v"+version) // same number as the newest changelog heading
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usageText)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usageText)
		return 2
	}
}

type common struct {
	cache   string
	proxy   string
	sumdb   string
	store   string
	timeout time.Duration
}

func (c *common) register(fs *flag.FlagSet, timeout time.Duration) {
	fs.StringVar(&c.cache, "cache", defaultCache(), "cache directory")
	fs.StringVar(&c.proxy, "proxy", "https://proxy.golang.org", "module proxy URL")
	fs.DurationVar(&c.timeout, "timeout", timeout, "overall time limit")
	fs.StringVar(&c.sumdb, "sumdb", os.Getenv("GOSUMDB"), "checksum database (GOSUMDB syntax; off disables)")
	fs.StringVar(&c.store, "store", "", `report store directory (default CACHE/reports; "off" disables)`)
}

func (c *common) analyzer(stderr io.Writer) (*analyze.Analyzer, error) {
	client := proxy.New(filepath.Join(c.cache, "dl"))
	client.BaseURL = c.proxy
	a := analyze.New(client, c.cache)
	// The flag replaces GOSUMDB; GONOSUMDB and GOPRIVATE come from the
	// environment. An empty value means sum.golang.org.
	v, err := sumcheck.FromEnv(func(k string) string {
		if k == "GOSUMDB" {
			return c.sumdb
		}
		return os.Getenv(k)
	}, proxy.New(""), filepath.Join(c.cache, "sumdb"))
	if err != nil {
		return nil, err
	}
	a.Sums = v
	a.Logf = func(format string, args ...any) {
		fmt.Fprintf(stderr, "semver-drift: "+format+"\n", args...)
	}
	switch c.store {
	case "off":
	case "":
		c.store = filepath.Join(c.cache, "reports")
		fallthrough
	default:
		if a.Store, err = store.Open(c.store); err != nil {
			return nil, err
		}
	}
	return a, nil
}

func defaultCache() string {
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "semver-drift")
	}
	return ".cache"
}

func runDiff(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.register(fs, 5*time.Minute)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 3 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	a, err := c.analyzer(stderr)
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	r, tm, err := a.Diff(ctx, fs.Arg(0), fs.Arg(1), fs.Arg(2))
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	if tm.FromStore {
		p, _ := a.Store.Path(fs.Arg(0), fs.Arg(1), fs.Arg(2))
		fmt.Fprintf(stderr, "semver-drift: stored report %s (use -store off to analyse again)\n", p)
	}
	if *asJSON {
		err = report.JSON(stdout, r)
	} else {
		err = report.Text(stdout, r)
	}
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	switch r.Status {
	case drift.StatusBreaking:
		return 1
	case drift.StatusUnknown:
		return 3
	}
	return 0
}

func runServe(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.register(fs, 5*time.Minute)
	addr := fs.String("addr", "127.0.0.1:7070", "loopback listen address")
	samplePath := fs.String("sample", filepath.Join("data", "sample", "releases.json"), "release-history sample")
	origins := fs.String("origins", "https://pkg.go.dev,chrome-extension://*", "allowed origins")
	projects := fs.String("projects", "", "directories impact may load projects from")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := server.CheckLoopback(*addr); err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	b, err := os.ReadFile(*samplePath)
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	var mods []sample.Module
	if err := json.Unmarshal(b, &mods); err != nil {
		fmt.Fprintln(stderr, "semver-drift: sample:", err)
		return 2
	}
	a, err := c.analyzer(stderr)
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	srv := server.New(a, mods, strings.Split(*origins, ","))
	srv.Store = a.Store
	for _, p := range strings.Split(*projects, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		abs, err := filepath.Abs(p) // the api takes absolute dirs, so the roots are absolute too
		if err != nil {
			fmt.Fprintln(stderr, "semver-drift:", err)
			return 2
		}
		srv.Projects = append(srv.Projects, abs)
	}
	fmt.Fprintf(stderr, "semver-drift: serving %d modules on http://%s/api/v1/\n", len(mods), *addr)
	if len(srv.Projects) > 0 {
		fmt.Fprintf(stderr, "semver-drift: impact may load projects under %s\n", strings.Join(srv.Projects, ", "))
	}
	hs := &http.Server{Addr: *addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	if err := hs.ListenAndServe(); err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 1
	}
	return 0
}

func runHistory(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("history", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.register(fs, 30*time.Minute)
	asJSON := fs.Bool("json", false, "print JSON")
	jobs := fs.Int("jobs", 4, "pairs analysed at the same time")
	depsdev := fs.String("depsdev", "https://api.deps.dev", `deps.dev API URL ("off" skips it)`)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 1 || *jobs < 1 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	mod := fs.Arg(0)
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	a, err := c.analyzer(stderr)
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	a.Proxy.DepsDevURL = *depsdev
	if *depsdev == "off" {
		a.Proxy.DepsDevURL = ""
	}
	m := sample.History(ctx, a.Proxy, mod)
	if m.Error == "" && len(m.Releases) > 0 {
		fmt.Fprintf(stderr, "semver-drift: %s: %d releases, %d pairs to analyse with %d jobs\n", mod, len(m.Releases), len(m.Pairs), *jobs)
	}
	tl, err := history.Build(ctx, a, m, history.Options{Jobs: *jobs, Progress: func(done, total int, p history.Pair) {
		note := ""
		if p.FromStore {
			note = " (stored)"
		}
		fmt.Fprintf(stderr, "semver-drift: [%d/%d] %s..%s %s %s%s\n", done, total, p.Old, p.New, p.Step, p.Status, note)
	}})
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	if *asJSON {
		err = report.JSON(stdout, tl)
	} else {
		err = report.Timeline(stdout, tl)
	}
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	switch {
	case tl.Summary.Breaking > 0:
		return 1
	case tl.Summary.Unknown > 0:
		return 3
	}
	return 0
}

func runUsage(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("usage", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	tests := fs.Bool("tests", false, "also read _test.go files")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 1 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	dir := "."
	if fs.NArg() == 1 {
		dir = fs.Arg(0)
	}
	res, err := usage.Load(dir, usage.Options{Tests: *tests})
	if err == nil && res.Module == "" {
		err = fmt.Errorf("no packages of a main module found in %s", dir) // eg a dir without go.mod
	}
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		err = enc.Encode(res)
	} else {
		err = usage.Text(stdout, res)
	}
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	if len(res.Errors) > 0 {
		return 3 // some refs may be missing
	}
	return 0
}

func runImpact(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("impact", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.register(fs, 5*time.Minute)
	asJSON := fs.Bool("json", false, "print JSON")
	tests := fs.Bool("tests", false, "also read _test.go files")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() < 1 || fs.NArg() > 2 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	mod, to, ok := strings.Cut(fs.Arg(0), "@")
	if !ok || mod == "" || !semver.IsValid(to) {
		fmt.Fprintf(stderr, "semver-drift: want <module>@<version> like example.com/m@v1.2.0, got %q\n", fs.Arg(0))
		return 2
	}
	dir := "."
	if fs.NArg() == 2 {
		dir = fs.Arg(1)
	}
	from, replace, err := impact.Required(dir, mod)
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	if from == to {
		fmt.Fprintf(stderr, "semver-drift: %s already requires %s %s\n", dir, mod, to)
		return 2
	}
	if semver.Compare(to, from) < 0 {
		fmt.Fprintf(stderr, "semver-drift: %s is older than the required %s, impact checks upgrades only\n", to, from) // a downgrade has no semver step to judge
		return 2
	}
	res, err := usage.Load(dir, usage.Options{Tests: *tests})
	if err == nil && res.Module == "" {
		err = fmt.Errorf("no packages of a main module found in %s", dir)
	}
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	a, err := c.analyzer(stderr)
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	d, _, err := a.Diff(ctx, mod, from, to)
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	r := impact.Build(res, d)
	r.Replace = replace // the diff is of proxy releases, the local copy may differ
	if *asJSON {
		err = report.JSON(stdout, r)
	} else {
		err = impact.Text(stdout, r)
	}
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	switch {
	case r.Affected():
		return 1 // a used symbol breaks, fail the ci job
	case d.Status == drift.StatusUnknown || len(r.Errors) > 0:
		return 3 // cant say it is safe
	}
	return 0
}
