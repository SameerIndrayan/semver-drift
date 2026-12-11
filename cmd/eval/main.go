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
	"strings"
	"sync"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/eval"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/report"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"github.com/SameerIndrayan/semver-drift/internal/sumcheck"
	"github.com/SameerIndrayan/semver-drift/internal/warnings"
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
	consumers, mods, err := readInputs(*consPath, *samplePath)
	if err != nil {
		return fail(err)
	}
	a, client, err := newAnalyzer(*cache, *proxyURL, *sumdb, *storeDir)
	if err != nil {
		return fail(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	start := time.Now()
	ups, err := collectUpgrades(ctx, client, consumers, mods, goVer, *cands)
	if err != nil {
		return fail(err)
	}
	fmt.Fprintf(stderr, "eval: %d upgrades in %d consumers\n", len(ups), len(consumers))
	if *limit > 0 && *limit < len(ups) {
		ups = ups[:*limit]
	}

	m, err := newMeasurer(a, *cache, *tmp, *fresh)
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(m.root)
	progress := stderr
	if *quiet {
		progress = nil
	}
	results := measureAll(ctx, m, ups, *jobs, progress)

	o := &eval.Output{
		Consumers: filepath.ToSlash(*consPath), Candidates: *cands, Go: goVer,
		Date: time.Now().UTC().Format("2006-01-02"), Summary: eval.Tally(results), Results: results,
	}
	if err := writeOutputs(*out, o, stdout); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stderr, "eval: wrote %s in %s\n", filepath.Join(*out, "eval.{json,md}"), time.Since(start).Round(time.Second))
	return 0
}

// readInputs reads the pinned consumers and the release lists of the sample
func readInputs(consPath, samplePath string) ([]eval.Consumer, []sample.Module, error) {
	f, err := os.Open(consPath)
	if err != nil {
		return nil, nil, err
	}
	consumers, err := eval.ReadConsumers(f)
	f.Close()
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", consPath, err)
	}
	b, err := os.ReadFile(samplePath)
	if err != nil {
		return nil, nil, err
	}
	var mods []sample.Module
	if err := json.Unmarshal(b, &mods); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", samplePath, err)
	}
	return consumers, mods, nil
}

// newAnalyzer sets up the proxy client, the checksum check and the report store the diffs use
func newAnalyzer(cache, proxyURL, sumdb, storeDir string) (*analyze.Analyzer, *proxy.Client, error) {
	client := proxy.New(filepath.Join(cache, "dl"))
	client.BaseURL = proxyURL
	a := analyze.New(client, cache)
	var err error
	a.Sums, err = sumcheck.FromEnv(func(k string) string {
		if k == "GOSUMDB" {
			return sumdb // the flag wins over the env
		}
		return os.Getenv(k)
	}, proxy.New(""), filepath.Join(cache, "sumdb"))
	if err != nil {
		return nil, nil, err
	}
	if storeDir != "off" {
		if storeDir == "" {
			storeDir = filepath.Join(cache, "warnings", "reports") // linux reports, shared with cmd/warnings
		}
		if a.Store, err = store.Open(storeDir); err != nil {
			return nil, nil, err
		}
	}
	return a, client, nil
}

// collectUpgrades lists every upgrade of every consumer with the candidates the local go can build
func collectUpgrades(ctx context.Context, client *proxy.Client, consumers []eval.Consumer, mods []sample.Module, goVer string, cands int) ([]eval.Upgrade, error) {
	var ups []eval.Upgrade
	for _, c := range consumers {
		gm, err := client.GoMod(ctx, c.Module, c.Version)
		if err != nil {
			return nil, fmt.Errorf("%s@%s go.mod: %w", c.Module, c.Version, err)
		}
		us, err := eval.Upgrades(c, gm, mods, 0)
		if err != nil {
			return nil, fmt.Errorf("%s@%s go.mod: %w", c.Module, c.Version, err)
		}
		for _, u := range us {
			u.Candidates = buildable(ctx, client, u.Module, u.Candidates, goVer, cands)
			ups = append(ups, u)
		}
	}
	return ups, nil
}

// newMeasurer makes the temp dir of this run, the caller removes m.root at the end
func newMeasurer(a *analyze.Analyzer, cache, tmp string, fresh bool) (*measurer, error) {
	abs, err := filepath.Abs(cache)
	if err != nil {
		return nil, err
	}
	if tmp == "" {
		tmp = filepath.Join(abs, "eval", "tmp")
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp(tmp, "run-")
	if err != nil {
		return nil, err
	}
	if root, err = filepath.EvalSymlinks(root); err != nil { // macos temp dirs sit behind a symlink, go prints the real path
		return nil, err
	}
	mc, err := exec.Command("go", "env", "GOMODCACHE").Output()
	if err != nil {
		return nil, fmt.Errorf("go env GOMODCACHE: %w", err)
	}
	m := &measurer{
		a:        a,
		root:     root,
		kept:     filepath.Join(abs, "eval", "results"),
		fresh:    fresh,
		modcache: strings.TrimSpace(string(mc)),
		cache:    abs,
		bases:    map[string]*base{},
	}
	m.home, _ = os.UserHomeDir()
	return m, nil
}

// measureAll measures the upgrades with jobs workers, results keep the order of ups, progress nil prints nothing
func measureAll(ctx context.Context, m *measurer, ups []eval.Upgrade, jobs int, progress io.Writer) []eval.Result {
	results := make([]eval.Result, len(ups))
	next := make(chan int)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for w := 0; w < jobs; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				t0 := time.Now()
				r := m.measure(ctx, ups[i])
				results[i] = r
				mu.Lock()
				done++
				if progress != nil {
					fmt.Fprintf(progress, "eval: [%d/%d] %s@%s %s raw %d reported %d errors %d tp %d fp %d fn %d (%s)\n", done, len(ups),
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
	return results
}

// writeOutputs writes eval.json and eval.md into out and the markdown to stdout too
func writeOutputs(out string, o *eval.Output, stdout io.Writer) error {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	if err := write(filepath.Join(out, "eval.json"), func(w io.Writer) error { return report.JSON(w, o) }); err != nil {
		return err
	}
	if err := write(filepath.Join(out, "eval.md"), func(w io.Writer) error { return eval.Markdown(w, o) }); err != nil {
		return err
	}
	return eval.Markdown(stdout, o)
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
