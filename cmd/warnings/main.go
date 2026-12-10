// Command warnings counts raw diff warnings against usage matched ones on real upgrades of pinned consumer releases,
// and counts the real breaks the matching misses by running go build before and after each upgrade
//
//	go run ./cmd/warnings -cache .cache
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/impact"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/report"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"github.com/SameerIndrayan/semver-drift/internal/sumcheck"
	"github.com/SameerIndrayan/semver-drift/internal/usage"
	"github.com/SameerIndrayan/semver-drift/internal/warnings"
	"golang.org/x/mod/semver"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// buildEnv locks the go command down the same way surface does: no cgo, no toolchain download, no workspace
// and builds for linux, the platform kubernetes and so most of the sample targets
var buildEnv = []string{"CGO_ENABLED=0", "GOTOOLCHAIN=local", "GOFLAGS=-mod=mod", "GOWORK=off", "GOOS=linux", "GOARCH=amd64"}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("warnings", flag.ContinueOnError)
	fs.SetOutput(stderr)
	samplePath := fs.String("sample", filepath.Join("data", "sample", "releases.json"), "consumer projects, one per sampled module")
	out := fs.String("out", filepath.Join("data", "results"), "directory for warnings.json and warnings.md")
	steps := fs.Int("steps", 2, "newest release steps per consumer that upgrade something")
	jobs := fs.Int("jobs", 4, "upgrades measured at the same time")
	limit := fs.Int("limit", 0, "measure only the first n upgrades (0 = all)")
	fresh := fs.Bool("fresh", false, "ignore results kept from an earlier run")
	cache := fs.String("cache", ".cache", "download, extraction and work cache")
	proxyURL := fs.String("proxy", "https://proxy.golang.org", "module proxy URL")
	sumdb := fs.String("sumdb", os.Getenv("GOSUMDB"), "checksum database (GOSUMDB syntax; off disables)")
	storeDir := fs.String("store", "", `report store (default CACHE/warnings/reports; "off" disables)`)
	timeout := fs.Duration("timeout", 6*time.Hour, "overall time limit")
	quiet := fs.Bool("q", false, "no progress line per upgrade")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *jobs < 1 || *steps < 1 {
		fs.Usage()
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "warnings:", err)
		return 2
	}
	for _, kv := range buildEnv {
		k, v, _ := strings.Cut(kv, "=")
		os.Setenv(k, v) // the dependency diffs load packages too, they must see the same platform as the build
	}
	goVer, err := localGo()
	if err != nil {
		return fail(err)
	}

	b, err := os.ReadFile(*samplePath)
	if err != nil {
		return fail(err)
	}
	var mods []sample.Module
	if err := json.Unmarshal(b, &mods); err != nil {
		return fail(fmt.Errorf("%s: %w", *samplePath, err))
	}

	client := proxy.New(filepath.Join(*cache, "dl"))
	client.BaseURL = *proxyURL
	a := analyze.New(client, *cache)
	a.Sums, err = sumcheck.FromEnv(func(k string) string {
		if k == "GOSUMDB" {
			return *sumdb
		}
		return os.Getenv(k)
	}, proxy.New(""), filepath.Join(*cache, "sumdb"))
	if err != nil {
		return fail(err)
	}
	if *storeDir != "off" {
		if *storeDir == "" {
			*storeDir = filepath.Join(*cache, "warnings", "reports") // own store, the reports here are for linux not the host
		}
		if a.Store, err = store.Open(*storeDir); err != nil {
			return fail(err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	start := time.Now()
	cases, skips := warnings.Cases(ctx, client, mods, *steps, goVer)
	fmt.Fprintf(stderr, "warnings: %d upgrades, %d consumer steps skipped\n", len(cases), len(skips))
	if *limit > 0 && *limit < len(cases) {
		cases = cases[:*limit]
	}

	mc, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		return fail(fmt.Errorf("go env GOMODCACHE: %w", err))
	}
	abs, err := filepath.Abs(*cache)
	if err != nil {
		return fail(err)
	}
	m := &measurer{
		a:        a,
		work:     filepath.Join(abs, "warnings", "work"), // absolute, go prints ../ paths relative to it
		kept:     filepath.Join(abs, "warnings", "results"),
		fresh:    *fresh,
		modcache: strings.TrimSpace(string(mc)),
		cache:    abs,
	}
	m.home, _ = os.UserHomeDir()
	results := make([]warnings.Result, len(cases))
	next := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for w := 0; w < *jobs; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				t0 := time.Now()
				r := m.measure(ctx, cases[i])
				results[i] = r
				mu.Lock()
				done++
				if !*quiet {
					fmt.Fprintf(stderr, "warnings: [%d/%d] %s %s raw %d matched %d errors %d missed %d (%s)\n", done, len(cases),
						cases[i].ID(), r.Status, r.Raw, r.Matched, r.ErrLines, len(r.Missed), time.Since(t0).Round(time.Second))
				}
				mu.Unlock()
			}
		}()
	}
	for i := range cases {
		next <- i
	}
	close(next)
	wg.Wait()

	o := &warnings.Output{
		Sample: filepath.ToSlash(*samplePath), Steps: *steps, Go: goVer,
		Date: time.Now().UTC().Format("2006-01-02"), Summary: warnings.Tally(results),
		Results: results, Skips: skips,
	}
	if o.Skips == nil {
		o.Skips = []warnings.Skip{}
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return fail(err)
	}
	if err := write(filepath.Join(*out, "warnings.json"), func(w io.Writer) error { return report.JSON(w, o) }); err != nil {
		return fail(err)
	}
	if err := write(filepath.Join(*out, "warnings.md"), func(w io.Writer) error { return warnings.Markdown(w, o) }); err != nil {
		return fail(err)
	}
	if err := warnings.Markdown(stdout, o); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stderr, "warnings: wrote %s in %s\n", filepath.Join(*out, "warnings.{json,md}"), time.Since(start).Round(time.Second))
	return 0
}

func write(name string, fn func(io.Writer) error) error {
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	if err := fn(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// localGo is the version of the go command on PATH, like 1.23.4
func localGo() (string, error) {
	out, err := exec.Command("go", "env", "GOVERSION").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOVERSION: %w", err)
	}
	v := strings.TrimPrefix(strings.TrimSpace(string(out)), "go")
	if v == "" {
		v = strings.TrimPrefix(runtime.Version(), "go")
	}
	return v, nil
}

type measurer struct {
	a     *analyze.Analyzer
	work  string // copies of consumer sources that get edited
	kept  string // one result file per upgrade so a rerun skips finished ones
	fresh bool

	modcache string // go env GOMODCACHE, errors in dependencies are shown relative to it
	cache    string // absolute cache dir, cut from notes so results hold no local paths
	home     string // home dir, shown as ~
}

// clean cuts local directories out of a note, the results are committed
func (m *measurer) clean(s string) string {
	sep := string(filepath.Separator)
	for _, p := range []string{m.work, m.modcache, m.cache} {
		if p != "" {
			s = strings.ReplaceAll(s, p+sep, "")
		}
	}
	if m.home != "" {
		s = strings.ReplaceAll(s, m.home+sep, "~"+sep) // a replace ../../.. can point above the cache
	}
	return s
}

func keyName(c warnings.Case) string {
	return strings.NewReplacer("/", "_", "@", "=", "+", "~").Replace(c.ID())
}

// measure runs one upgrade, a kept result is reused unless it ended in an error
func (m *measurer) measure(ctx context.Context, c warnings.Case) warnings.Result {
	file := filepath.Join(m.kept, keyName(c)+".json")
	if !m.fresh {
		if b, err := os.ReadFile(file); err == nil {
			var r warnings.Result
			if json.Unmarshal(b, &r) == nil && r.Case == c && r.Status != warnings.StatusError {
				r.Note = m.clean(r.Note)
				return r
			}
		}
	}
	r := m.measureNow(ctx, c)
	r.Case = c
	r.Note = m.clean(r.Note)
	if r.Status != warnings.StatusError && ctx.Err() == nil {
		if err := os.MkdirAll(m.kept, 0o755); err == nil {
			if b, err := json.MarshalIndent(r, "", " "); err == nil {
				os.WriteFile(file, b, 0o644) // best effort, a lost file only means the upgrade is measured again
			}
		}
	}
	return r
}

func (m *measurer) measureNow(ctx context.Context, c warnings.Case) warnings.Result {
	errResult := func(status, format string, args ...any) warnings.Result {
		return warnings.Result{Status: status, Note: fmt.Sprintf(format, args...)}
	}
	src, err := m.a.Source(ctx, c.Consumer, c.Version)
	if err != nil {
		return errResult(warnings.StatusError, "download consumer: %v", err)
	}
	dir := filepath.Join(m.work, keyName(c))
	os.RemoveAll(dir)
	defer os.RemoveAll(dir)
	if err := copyTree(src, dir); err != nil {
		return errResult(warnings.StatusError, "copy: %v", err)
	}

	sel, err := goCmd(ctx, dir, "list", "-m", "-f", "{{.Version}}", c.Module)
	if err != nil {
		return errResult(warnings.StatusBaseline, "go list -m: %s", short(sel))
	}
	selected := strings.TrimSpace(sel)
	if semver.Compare(selected, c.To) >= 0 {
		r := errResult(warnings.StatusNoChange, "build list already has %s", selected)
		r.Selected = selected
		return r
	}
	before, err := goCmd(ctx, dir, "list", "-m", "all")
	if err != nil {
		return errResult(warnings.StatusBaseline, "go list -m all: %s", short(before))
	}
	if out, err := goCmd(ctx, dir, "build", "-gcflags=-e", "./..."); err != nil {
		errs, other := warnings.ParseBuild(out, dir, m.modcache)
		if len(errs) > 0 || len(warnings.GoProblems(other)) > 0 {
			return errResult(warnings.StatusBaseline, "go build: %s", short(out))
		}
		// only link errors, every package compiled, which is all this measures
	}
	use, err := usage.Load(dir, usage.Options{Env: buildEnv})
	if err != nil {
		return errResult(warnings.StatusError, "usage: %v", err)
	}
	d, _, err := m.a.Diff(ctx, c.Module, selected, c.To)
	if err != nil {
		return errResult(warnings.StatusError, "diff: %v", err)
	}
	if d.Status == drift.StatusUnknown {
		r := errResult(warnings.StatusUnknown, "%s", short(strings.Join(d.Errors, "\n")))
		r.Selected = selected
		return r
	}
	rep := impact.Build(use, d)

	if out, err := goCmd(ctx, dir, "mod", "edit", "-require="+c.Module+"@"+c.To); err != nil {
		return errResult(warnings.StatusError, "go mod edit: %s", short(out))
	}
	after, err := goCmd(ctx, dir, "list", "-m", "all")
	if err != nil {
		r := errResult(warnings.StatusUnresolved, "go list -m all: %s", short(after))
		r.Selected = selected
		return r
	}
	out, buildErr := goCmd(ctx, dir, "build", "-gcflags=-e", "./...")
	errs, other := warnings.ParseBuild(out, dir, m.modcache)
	if buildErr != nil && len(errs) == 0 && len(warnings.GoProblems(other)) > 0 {
		r := errResult(warnings.StatusUnresolved, "go build: %s", short(strings.Join(warnings.GoProblems(other), "\n")))
		r.Selected = selected
		return r
	}
	r := warnings.Score(rep, errs)
	r.Status = warnings.StatusMeasured
	r.Selected = selected
	r.Moved = moved(before, after, c.Module)
	if len(use.Errors) > 0 {
		r.Note = "usage: " + short(strings.Join(use.Errors, "\n"))
	}
	return r
}

// goCmd runs the go command in dir with the locked down environment, stdout and stderr together
func goCmd(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), buildEnv...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// moved lists the modules other than mod whose selected version the upgrade changed
func moved(before, after, mod string) []string {
	parse := func(s string) map[string]string {
		m := map[string]string{}
		for _, line := range strings.Split(s, "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 && !strings.HasPrefix(f[0], "go:") {
				m[f[0]] = f[1]
			}
		}
		return m
	}
	b, a := parse(before), parse(after)
	var out []string
	for p, v := range a {
		if p != mod && b[p] != v {
			was := b[p]
			if was == "" {
				was = "none" // newly in the graph
			}
			out = append(out, p+"@"+was+".."+v)
		}
	}
	sort.Strings(out)
	return out
}

// short keeps the first lines of a long go error, enough to read the reason
func short(s string) string {
	var keep []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if strings.HasPrefix(l, "go: downloading") || strings.TrimSpace(l) == "" {
			continue
		}
		keep = append(keep, l)
		if len(keep) == 3 {
			break
		}
	}
	return strings.Join(keep, " / ")
}

// copyTree copies the extracted consumer so go mod edit and go build can write to it, the extraction stays clean
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if !d.Type().IsRegular() {
			return errors.New("not a regular file: " + rel) // extraction rejects links, this should not happen
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
}
