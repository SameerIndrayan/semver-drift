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
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/report"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/server"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"github.com/SameerIndrayan/semver-drift/internal/sumcheck"
)

const usage = `semver-drift: API drift between Go module releases

Usage:
  semver-drift diff [flags] <module> <old-version> <new-version>
  semver-drift serve [flags]
  semver-drift version

Exit status of diff: 0 compatible, 1 incompatible changes, 3 unknown
(a release could not be downloaded or type-checked), 2 usage error.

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

Flags of serve:
  -addr ADDR     loopback address to listen on (default 127.0.0.1:7070)
  -sample FILE   release-history sample (default data/sample/releases.json)
  -origins LIST  comma-separated allowed origins
                 (default https://pkg.go.dev,chrome-extension://*)
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "diff":
		return runDiff(args[1:], stdout, stderr)
	case "serve":
		return runServe(args[1:], stderr)
	case "version":
		fmt.Fprintln(stdout, "semver-drift dev")
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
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

func (c *common) register(fs *flag.FlagSet) {
	fs.StringVar(&c.cache, "cache", defaultCache(), "cache directory")
	fs.StringVar(&c.proxy, "proxy", "https://proxy.golang.org", "module proxy URL")
	fs.DurationVar(&c.timeout, "timeout", 5*time.Minute, "overall time limit")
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
	c.register(fs)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 3 {
		fmt.Fprint(stderr, usage)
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
	c.register(fs)
	addr := fs.String("addr", "127.0.0.1:7070", "loopback listen address")
	samplePath := fs.String("sample", filepath.Join("data", "sample", "releases.json"), "release-history sample")
	origins := fs.String("origins", "https://pkg.go.dev,chrome-extension://*", "allowed origins")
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
	fmt.Fprintf(stderr, "semver-drift: serving %d modules on http://%s/api/v1/\n", len(mods), *addr)
	hs := &http.Server{Addr: *addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	if err := hs.ListenAndServe(); err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 1
	}
	return 0
}
