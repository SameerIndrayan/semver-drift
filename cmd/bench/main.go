// Command bench measures how long semver-drift takes to analyse release
// pairs, per stage (fetch, load, diff), cold and cached.
//
//	go run ./cmd/bench                                   # offline: the hand-written fixture pair, run in ci
//	go run ./cmd/bench -real                             # the six hand-picked real pairs
//	go run ./cmd/bench -sample data/sample/releases.json # n pairs drawn by seed from the study sample
//
// Cold runs use a fresh semver-drift cache, but dependencies of the analysed
// module are resolved through the normal Go module cache, which is shared
// between runs; the first run on a machine is therefore slower than "cold".
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/bench"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/testproxy"
)

var realPairs = []bench.Pair{
	{Module: "github.com/spf13/cobra", Old: "v1.7.0", New: "v1.8.0", Step: "minor"},
	{Module: "github.com/stretchr/testify", Old: "v1.8.4", New: "v1.9.0", Step: "minor"},
	{Module: "github.com/stretchr/testify", Old: "v1.9.0", New: "v1.10.0", Step: "minor"},
	{Module: "github.com/stretchr/testify", Old: "v1.10.0", New: "v1.11.0", Step: "minor"},
	{Module: "github.com/stretchr/testify", Old: "v1.11.1", New: "v1.12.0", Step: "minor"},
	{Module: "gopkg.in/yaml.v3", Old: "v3.0.0", New: "v3.0.1", Step: "patch"},
}

type tb struct{ cleanups []func() }

func (t *tb) Helper()           {}
func (t *tb) Fatal(args ...any) { log.Fatal(args...) }
func (t *tb) Cleanup(f func())  { t.cleanups = append(t.cleanups, f) }
func (t *tb) close() {
	for _, f := range t.cleanups {
		f()
	}
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		log.Fatal(err)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("bench", flag.ContinueOnError)
	fs.SetOutput(stderr)
	real := fs.Bool("real", false, "the six hand-picked pairs from proxy.golang.org")
	samplePath := fs.String("sample", "", "draw pairs from this releases.json (data/sample/releases.json)")
	nPairs := fs.Int("pairs", 30, "with -sample: how many pairs to draw")
	seed := fs.String("seed", "issue-15", "with -sample: seed for the draw")
	reps := fs.Int("n", 3, "cached repetitions per pair")
	proxyURL := fs.String("proxy", "https://proxy.golang.org", "module proxy for -real and -sample")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *reps < 1 {
		return errors.New("-n must be at least 1")
	}
	if *real && *samplePath != "" {
		return errors.New("use -real or -sample, not both")
	}

	work, err := os.MkdirTemp("", "semver-drift-bench-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)

	baseURL := *proxyURL
	var pairs []bench.Pair
	switch {
	case *samplePath != "":
		b, err := os.ReadFile(*samplePath)
		if err != nil {
			return err
		}
		var ms []sample.Module
		if err := json.Unmarshal(b, &ms); err != nil {
			return fmt.Errorf("%s: %w", *samplePath, err)
		}
		pairs = bench.Draw(ms, *nPairs, *seed)
		if len(pairs) == 0 {
			return fmt.Errorf("%s has no release pairs", *samplePath)
		}
		fmt.Fprintf(stdout, "drew %d pairs from %s with seed %q\n\n", len(pairs), *samplePath, *seed)
	case *real:
		pairs = realPairs
	default:
		t := &tb{}
		defer t.close()
		fx := filepath.Join("testdata", "fixtures", "shapes")
		srv := testproxy.New(t, "example.com/shapes", []testproxy.Release{
			{Version: "v1.0.0", Dir: filepath.Join(fx, "v1.0.0"), Time: time.Now()},
			{Version: "v1.1.0", Dir: filepath.Join(fx, "v1.1.0"), Time: time.Now()},
		})
		baseURL = srv.URL
		pairs = []bench.Pair{{Module: "example.com/shapes", Old: "v1.0.0", New: "v1.1.0", Step: "minor"}}
	}

	fmt.Fprintln(stdout, "| module | pair | step | status | incompatible | cold fetch | cold load | cold diff | cold total | cached fetch | cached load | cached diff | cached total |")
	fmt.Fprintln(stdout, "|---|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|")
	var colds, cacheds []bench.Stages
	status := map[drift.Status]int{}
	ctx := context.Background()
	for i, p := range pairs {
		cache := filepath.Join(work, fmt.Sprint(i)) // own cache per pair so the first call is cold
		newAnalyzer := func() *analyze.Analyzer {
			c := proxy.New(filepath.Join(cache, "dl"))
			c.BaseURL = baseURL
			return analyze.New(c, cache)
		}
		rep, cold, err := timed(ctx, newAnalyzer(), p)
		if err != nil {
			return err
		}
		var runs []bench.Stages
		for r := 0; r < *reps; r++ {
			_, s, err := timed(ctx, newAnalyzer(), p) // new analyzer has an empty in-memory cache, so zips and sources come from disk and load runs again
			if err != nil {
				return err
			}
			runs = append(runs, s)
		}
		cached := bench.MedianStages(runs)
		colds, cacheds = append(colds, cold), append(cacheds, cached)
		status[rep.Status]++
		fmt.Fprintf(stdout, "| %s | %s..%s | %s | %s | %d | %s | %s | %s | %s | %s | %s | %s | %s |\n",
			p.Module, p.Old, p.New, p.Step, rep.Status, len(rep.Breaking()),
			msf(cold.Fetch), msf(cold.Load), msf(cold.Diff), msf(cold.Total),
			msf(cached.Fetch), msf(cached.Load), msf(cached.Diff), msf(cached.Total))
		os.RemoveAll(cache) // keeps the temp dir small on a long sample run
	}

	fmt.Fprintf(stdout, "\npairs: %d (%s), cached runs per pair: %d, times in ms\n\n", len(pairs), statusLine(status), *reps)
	fmt.Fprintln(stdout, "| stage | cold median | cold p90 | cached median | cached p90 |")
	fmt.Fprintln(stdout, "|---|---:|---:|---:|---:|")
	rows := bench.Summarize(colds, cacheds)
	for i := 0; i+1 < len(rows); i += 2 { // rows come as cold then cached for each stage
		fmt.Fprintf(stdout, "| %s | %s | %s | %s | %s |\n", rows[i].Stage, msf(rows[i].Median), msf(rows[i].P90), msf(rows[i+1].Median), msf(rows[i+1].P90))
	}
	return nil
}

func timed(ctx context.Context, a *analyze.Analyzer, p bench.Pair) (*drift.Report, bench.Stages, error) {
	t0 := time.Now()
	rep, tm, err := a.Diff(ctx, p.Module, p.Old, p.New)
	total := time.Since(t0)
	if err != nil {
		return nil, bench.Stages{}, fmt.Errorf("%s %s..%s: %w", p.Module, p.Old, p.New, err)
	}
	return rep, bench.Stages{Fetch: tm.Fetch, Load: tm.Load, Diff: tm.Diff, Total: total}, nil
}

func statusLine(n map[drift.Status]int) string {
	var keys []string
	for k := range n {
		keys = append(keys, string(k))
	}
	sort.Strings(keys)
	s := ""
	for i, k := range keys {
		if i > 0 {
			s += ", "
		}
		s += fmt.Sprintf("%d %s", n[drift.Status(k)], k)
	}
	return s
}

func msf(d time.Duration) string {
	v := float64(d.Microseconds()) / 1000
	switch {
	case v < 1:
		return fmt.Sprintf("%.2f", v) // diff is often under a ms, whole numbers would show 0
	case v < 10:
		return fmt.Sprintf("%.1f", v)
	}
	return fmt.Sprintf("%.0f", v)
}
