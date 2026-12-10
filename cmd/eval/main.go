// Command eval applies real upgrades to pinned open source consumer projects with go get, builds them with go build
// and scores the impact predictions against the compiler errors, precision and recall per line and per upgrade
//
//	go run ./cmd/eval -cache .cache
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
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
	"github.com/SameerIndrayan/semver-drift/internal/eval"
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

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	fs.SetOutput(stderr)
	consPath := fs.String("consumers", filepath.Join("data", "eval", "consumers.json"), "pinned consumer projects")
	samplePath := fs.String("sample", filepath.Join("data", "sample", "releases.json"), "release lists of the dependencies to upgrade")
	out := fs.String("out", filepath.Join("data", "results"), "directory for eval.json and eval.md")
	cands := fs.Int("candidates", 6, "newest releases per dependency that go get tries, newest first")
	jobs := fs.Int("jobs", 4, "upgrades measured at the same time")
	limit := fs.Int("limit", 0, "measure only the first n upgrades (0 = all)")
	fresh := fs.Bool("fresh", false, "ignore results kept from an earlier run")
	cache := fs.String("cache", ".cache", "download, extraction and work cache")
	tmp := fs.String("tmp", "", "parent of the temp dirs consumers are built in (default CACHE/eval/tmp)")
	proxyURL := fs.String("proxy", "https://proxy.golang.org", "module proxy URL")
	sumdb := fs.String("sumdb", os.Getenv("GOSUMDB"), "checksum database (GOSUMDB syntax; off disables)")
	storeDir := fs.String("store", "", `report store (default CACHE/warnings/reports, same linux diffs; "off" disables)`)
	timeout := fs.Duration("timeout", 6*time.Hour, "overall time limit")
	quiet := fs.Bool("q", false, "no progress line per upgrade")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *jobs < 1 || *cands < 1 {
		fs.Usage()
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "eval:", err)
		return 2
	}
	for _, kv := range warnings.BuildEnv {
		k, v, _ := strings.Cut(kv, "=")
		os.Setenv(k, v) // the diffs load packages too, same platform as the build
	}
	goVer, err := localGo()
	if err != nil {
		return fail(err)
	}
	f, err := os.Open(*consPath)
	if err != nil {
		return fail(err)
	}
	consumers, err := eval.ReadConsumers(f)
	f.Close()
	if err != nil {
		return fail(fmt.Errorf("%s: %w", *consPath, err))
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
			*storeDir = filepath.Join(*cache, "warnings", "reports") // linux reports, shared with cmd/warnings
		}
		if a.Store, err = store.Open(*storeDir); err != nil {
			return fail(err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	start := time.Now()
	var ups []eval.Upgrade
	for _, c := range consumers {
		gm, err := client.GoMod(ctx, c.Module, c.Version)
		if err != nil {
			return fail(fmt.Errorf("%s@%s go.mod: %w", c.Module, c.Version, err))
		}
		us, err := eval.Upgrades(c, gm, mods, 0)
		if err != nil {
			return fail(fmt.Errorf("%s@%s go.mod: %w", c.Module, c.Version, err))
		}
		for _, u := range us {
			u.Candidates = buildable(ctx, client, u.Module, u.Candidates, goVer, *cands)
			ups = append(ups, u)
		}
	}
	fmt.Fprintf(stderr, "eval: %d upgrades in %d consumers\n", len(ups), len(consumers))
	if *limit > 0 && *limit < len(ups) {
		ups = ups[:*limit]
	}

	abs, err := filepath.Abs(*cache)
	if err != nil {
		return fail(err)
	}
	if *tmp == "" {
		*tmp = filepath.Join(abs, "eval", "tmp")
	}
	if err := os.MkdirAll(*tmp, 0o755); err != nil {
		return fail(err)
	}
	root, err := os.MkdirTemp(*tmp, "run-")
	if err != nil {
		return fail(err)
	}
	if root, err = filepath.EvalSymlinks(root); err != nil { // macos temp dirs sit behind a symlink, go prints the real path
		return fail(err)
	}
	defer os.RemoveAll(root)
	mc, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		return fail(fmt.Errorf("go env GOMODCACHE: %w", err))
	}
	m := &measurer{
		a:        a,
		root:     root,
		kept:     filepath.Join(abs, "eval", "results"),
		fresh:    *fresh,
		modcache: strings.TrimSpace(string(mc)),
		cache:    abs,
		bases:    map[string]*base{},
	}
	m.home, _ = os.UserHomeDir()

	results := make([]eval.Result, len(ups))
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
				r := m.measure(ctx, ups[i])
				results[i] = r
				mu.Lock()
				done++
				if !*quiet {
					fmt.Fprintf(stderr, "eval: [%d/%d] %s@%s %s raw %d reported %d errors %d tp %d fp %d fn %d (%s)\n", done, len(ups),
						ups[i].ID(), r.To, r.Status, r.Raw(), len(r.Predicted), r.ErrLines, len(r.TP), len(r.FP), len(r.FN), time.Since(t0).Round(time.Second))
				}
				mu.Unlock()
			}
		}()
	}
	for i := range ups {
		next <- i
	}
	close(next)
	wg.Wait()

	o := &eval.Output{
		Consumers: filepath.ToSlash(*consPath), Candidates: *cands, Go: goVer,
		Date: time.Now().UTC().Format("2006-01-02"), Summary: eval.Tally(results), Results: results,
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return fail(err)
	}
	if err := write(filepath.Join(*out, "eval.json"), func(w io.Writer) error { return report.JSON(w, o) }); err != nil {
		return fail(err)
	}
	if err := write(filepath.Join(*out, "eval.md"), func(w io.Writer) error { return eval.Markdown(w, o) }); err != nil {
		return fail(err)
	}
	if err := eval.Markdown(stdout, o); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stderr, "eval: wrote %s in %s\n", filepath.Join(*out, "eval.{json,md}"), time.Since(start).Round(time.Second))
	return 0
}

// buildable keeps the first n releases whose own go.mod the local go can build, newest first
func buildable(ctx context.Context, src warnings.GoModSource, mod string, vs []string, goVer string, n int) []string {
	var out []string
	for _, v := range vs {
		g, err := src.GoMod(ctx, mod, v)
		if err != nil || !warnings.GoOK(g, goVer) {
			continue // needs a newer go, go get would refuse it here
		}
		out = append(out, v)
		if len(out) == n {
			break
		}
	}
	return out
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

// base is a consumer built once before any upgrade, every upgrade starts from a copy of it
type base struct {
	once  sync.Once
	dir   string
	list  map[string]string // go list -m all, module to selected version
	use   *usage.Result
	spans eval.SpanFunc // statement ends in the consumer files, go get does not touch them
	err   string        // why the consumer does not build here, empty when it does
}

type measurer struct {
	a     *analyze.Analyzer
	root  string // temp dir of this run, removed at the end
	kept  string // one result file per upgrade so a rerun skips finished ones
	fresh bool

	modcache string // go env GOMODCACHE, errors in dependencies are shown relative to it
	cache    string // absolute cache dir, cut from notes
	home     string // home dir, shown as ~

	mu    sync.Mutex
	bases map[string]*base
}

// clean cuts local directories out of a note, the results are committed
func (m *measurer) clean(s string) string {
	sep := string(filepath.Separator)
	for _, p := range []string{m.root, m.modcache, m.cache} {
		if p != "" {
			s = strings.ReplaceAll(s, p+sep, "")
		}
	}
	if m.home != "" {
		s = strings.ReplaceAll(s, m.home+sep, "~"+sep)
	}
	return s
}

func keyName(u eval.Upgrade) string {
	return strings.NewReplacer("/", "_", "@", "=", "+", "~").Replace(u.ID())
}

// measure runs one upgrade, a kept result is reused unless it ended in an error
func (m *measurer) measure(ctx context.Context, u eval.Upgrade) eval.Result {
	file := filepath.Join(m.kept, keyName(u)+".json")
	if !m.fresh {
		if b, err := os.ReadFile(file); err == nil {
			var r eval.Result
			if json.Unmarshal(b, &r) == nil && sameUpgrade(r.Upgrade, u) && r.Status != eval.StatusError {
				return r
			}
		}
	}
	r := m.measureNow(ctx, u)
	r.Upgrade = u
	r.Note = m.clean(r.Note)
	if r.Status != eval.StatusError && ctx.Err() == nil {
		if err := os.MkdirAll(m.kept, 0o755); err == nil {
			if b, err := json.MarshalIndent(r, "", " "); err == nil {
				os.WriteFile(file, b, 0o644) // best effort, a lost file only means the upgrade is measured again
			}
		}
	}
	return r
}

func sameUpgrade(a, b eval.Upgrade) bool {
	return a.ID() == b.ID() && a.From == b.From && strings.Join(a.Candidates, " ") == strings.Join(b.Candidates, " ")
}

// baseline downloads the consumer once, builds it and loads its usage
func (m *measurer) baseline(ctx context.Context, u eval.Upgrade) *base {
	key := u.Consumer + "@" + u.Version
	m.mu.Lock()
	b := m.bases[key]
	if b == nil {
		b = &base{}
		m.bases[key] = b
	}
	m.mu.Unlock()
	b.once.Do(func() {
		src, err := m.a.Source(ctx, u.Consumer, u.Version)
		if err != nil {
			b.err = "download consumer: " + err.Error()
			return
		}
		b.dir = filepath.Join(m.root, "base", keyName(eval.Upgrade{Consumer: u.Consumer, Version: u.Version}))
		if err := warnings.CopyTree(src, b.dir); err != nil {
			b.err = "copy: " + err.Error()
			return
		}
		if out, err := warnings.GoCmd(ctx, b.dir, "build", "-gcflags=-e", "./..."); err != nil {
			errs, other := warnings.ParseBuild(out, b.dir, m.modcache)
			if len(errs) > 0 || len(warnings.GoProblems(other)) > 0 {
				b.err = "go build: " + warnings.Short(out)
				return
			}
			// only link errors, every package compiled, which is all this checks
		}
		list, err := warnings.GoCmd(ctx, b.dir, "list", "-m", "all")
		if err != nil {
			b.err = "go list -m all: " + warnings.Short(list)
			return
		}
		b.list = listM(list)
		b.spans = eval.Spans(b.dir)
		if b.use, err = usage.Load(b.dir, usage.Options{Env: warnings.BuildEnv}); err != nil {
			b.err = "usage: " + err.Error()
		}
	})
	return b
}

func (m *measurer) measureNow(ctx context.Context, u eval.Upgrade) eval.Result {
	res := func(status, format string, args ...any) eval.Result {
		return eval.Result{Status: status, Note: fmt.Sprintf(format, args...)}
	}
	b := m.baseline(ctx, u)
	if b.err != "" {
		status := eval.StatusBaseline
		if strings.HasPrefix(b.err, "download") || strings.HasPrefix(b.err, "copy") {
			status = eval.StatusError
		}
		return res(status, "%s", b.err)
	}
	selected := b.list[u.Module]
	var try []string
	for _, v := range u.Candidates {
		if semver.Compare(v, selected) > 0 {
			try = append(try, v)
		}
	}
	if len(try) == 0 {
		r := res(eval.StatusNoChange, "build list has %s, candidates %s", selected, strings.Join(u.Candidates, " "))
		r.Selected = selected
		return r
	}

	dir, err := os.MkdirTemp(m.root, "up-")
	if err != nil {
		return res(eval.StatusError, "temp dir: %v", err)
	}
	defer os.RemoveAll(dir)
	var to string
	var refused []string
	for _, v := range try {
		os.RemoveAll(dir)
		if err := warnings.CopyTree(b.dir, dir); err != nil {
			return res(eval.StatusError, "copy: %v", err)
		}
		out, err := goGet(ctx, dir, u.Module+"@"+v)
		if err == nil {
			to = v
			break
		}
		refused = append(refused, v+": "+warnings.Short(out))
	}
	if to == "" {
		r := res(eval.StatusNoTarget, "go get refused every candidate: %s", strings.Join(refused, " / "))
		r.Selected = selected
		return r
	}
	afterOut, err := warnings.GoCmd(ctx, dir, "list", "-m", "all")
	if err != nil {
		r := res(eval.StatusUnresolved, "go list -m all: %s", warnings.Short(afterOut))
		r.Selected, r.To = selected, to
		return r
	}
	after := listM(afterOut)

	refs := map[string]int{}
	for _, ref := range b.use.Refs {
		refs[ref.Module]++
	}
	var reps []*impact.Report
	var moved []string
	for _, mod := range sortedKeys(after) {
		old, now := b.list[mod], after[mod]
		if old == now || mod == b.use.Module {
			continue
		}
		if old == "" {
			old = "none" // new in the graph
		}
		moved = append(moved, mod+"@"+old+".."+now)
		if refs[mod] == 0 || old == "none" || now == "" {
			continue // a module the consumer does not reference cannot break a line of its own code
		}
		if semver.Compare(now, old) < 0 {
			continue // go get never lowers a module that is not the target, guard anyway
		}
		d, _, err := m.a.Diff(ctx, mod, old, now)
		if err != nil {
			return res(eval.StatusError, "diff %s: %v", mod, err)
		}
		if d.Status == drift.StatusUnknown {
			r := res(eval.StatusUnknown, "%s %s..%s: %s", mod, old, now, warnings.Short(strings.Join(d.Errors, "\n")))
			r.Selected, r.To, r.Moved = selected, to, moved
			return r
		}
		reps = append(reps, impact.Build(b.use, d))
	}

	if out, err := warnings.GoCmd(ctx, dir, "mod", "download"); err != nil {
		r := res(eval.StatusUnresolved, "go mod download: %s", warnings.Short(out))
		r.Selected, r.To, r.Moved = selected, to, moved
		return r
	}
	out, buildErr := goRun(ctx, dir, []string{"GOPROXY=off"}, "build", "-gcflags=-e", "./...") // a removed package is an error at its import line, not a hunt for a newer module
	errs, other := warnings.ParseBuild(out, dir, m.modcache)
	if buildErr != nil && len(errs) == 0 && len(warnings.GoProblems(other)) > 0 {
		r := res(eval.StatusUnresolved, "go build: %s", warnings.Short(strings.Join(warnings.GoProblems(other), "\n")))
		r.Selected, r.To, r.Moved = selected, to, moved
		return r
	}
	r := eval.Score(reps, errs, b.spans)
	r.Status = eval.StatusMeasured
	r.Selected, r.To, r.Moved = selected, to, moved
	if len(refused) > 0 {
		r.Note = "go get refused " + strings.Join(refused, " / ")
	}
	if len(b.use.Errors) > 0 {
		r.Note = strings.TrimPrefix(r.Note+"; usage: "+warnings.Short(strings.Join(b.use.Errors, "\n")), "; ")
	}
	return r
}

// goGet runs go get, without -mod=mod which go get does not need, everything else locked down as for the build
func goGet(ctx context.Context, dir, arg string) (string, error) {
	return goRun(ctx, dir, []string{"GOFLAGS="}, "get", arg)
}

// goRun runs the go command with the locked down env and the extra settings after it, which win
func goRun(ctx context.Context, dir string, extra []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), warnings.BuildEnv...), extra...) // later entries win in exec
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// listM reads go list -m all into module -> version, the main module has no version
func listM(s string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 0, strings.HasPrefix(f[0], "go:"):
			continue
		case len(f) >= 4 && f[2] == "=>": // replaced, the left version is the one in the build list
			out[f[0]] = f[1]
		case len(f) >= 2:
			out[f[0]] = f[1]
		default:
			out[f[0]] = "" // main module
		}
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
