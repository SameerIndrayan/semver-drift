// Command study answers the first research question over the committed
// sample: the share of release pairs with at least one incompatible API
// change, for v1+ patch steps, v1+ minor steps and v0 steps, with module,
// pair and unknown counts.
//
//	go run ./cmd/study -cache .cache
//
// It reads data/sample/releases.json (the pairs are taken as committed,
// not fetched again), analyses every patch, minor and v0 pair, and writes
// data/results/study.json and data/results/study.md. Reports are kept in
// the report store, so a second run reads them from disk; unknown pairs
// are analysed again. Pairs that failed because the network did (a timed
// out dependency download, say) get up to -retries more passes.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/report"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"github.com/SameerIndrayan/semver-drift/internal/study"
	"github.com/SameerIndrayan/semver-drift/internal/sumcheck"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("study", flag.ContinueOnError)
	fs.SetOutput(stderr)
	samplePath := fs.String("sample", filepath.Join("data", "sample", "releases.json"), "release-history sample")
	out := fs.String("out", filepath.Join("data", "results"), "directory for study.json and study.md")
	jobs := fs.Int("jobs", 4, "pairs analysed at the same time, across modules")
	retries := fs.Int("retries", 2, "extra passes over pairs that failed for a network reason")
	retryWait := fs.Duration("retry-wait", time.Minute, "pause before each retry pass")
	cache := fs.String("cache", defaultCache(), "download and extraction cache")
	proxyURL := fs.String("proxy", "https://proxy.golang.org", "module proxy URL")
	sumdb := fs.String("sumdb", os.Getenv("GOSUMDB"), "checksum database (GOSUMDB syntax; off disables)")
	storeDir := fs.String("store", "", `report store (default CACHE/reports; "off" disables)`)
	timeout := fs.Duration("timeout", 6*time.Hour, "overall time limit")
	quiet := fs.Bool("q", false, "no progress line per pair")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *jobs < 1 || *retries < 0 {
		fs.Usage()
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "study:", err)
		return 2
	}

	b, err := os.ReadFile(*samplePath)
	if err != nil {
		return fail(err)
	}
	var mods []sample.Module
	if err := json.Unmarshal(b, &mods); err != nil {
		return fail(fmt.Errorf("%s: %w", *samplePath, err))
	}
	if err := sample.Validate(mods); err != nil {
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
	a.Logf = func(format string, args ...any) { fmt.Fprintf(stderr, "study: "+format+"\n", args...) }
	if *storeDir != "off" {
		if *storeDir == "" {
			*storeDir = filepath.Join(*cache, "reports")
		}
		if a.Store, err = store.Open(*storeDir); err != nil {
			return fail(err)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	start := time.Now()
	res, err := study.Run(ctx, a, mods, study.Options{
		Jobs:      *jobs,
		Forget:    a.Forget,
		Retries:   *retries,
		RetryWait: *retryWait,
		Progress: func(done, total int, module string, p study.Pair) {
			if *quiet {
				return
			}
			note := ""
			if p.Reason != "" {
				note = " (" + p.Reason + ")"
			}
			fmt.Fprintf(stderr, "study: [%d/%d] %s %s..%s %s %s%s\n", done, total, module, p.Old, p.New, p.Step, p.Status, note)
		},
	})
	if err != nil {
		return fail(err)
	}

	if err := os.MkdirAll(*out, 0o755); err != nil {
		return fail(err)
	}
	jf, err := os.Create(filepath.Join(*out, "study.json"))
	if err != nil {
		return fail(err)
	}
	if err := report.JSON(jf, res); err != nil {
		jf.Close()
		return fail(err)
	}
	if err := jf.Close(); err != nil {
		return fail(err)
	}
	mf, err := os.Create(filepath.Join(*out, "study.md"))
	if err != nil {
		return fail(err)
	}
	if err := study.Markdown(mf, res); err != nil {
		mf.Close()
		return fail(err)
	}
	if err := mf.Close(); err != nil {
		return fail(err)
	}
	if err := study.Markdown(stdout, res); err != nil {
		return fail(err)
	}
	fmt.Fprintf(stderr, "study: wrote %s and %s in %s\n", filepath.Join(*out, "study.json"),
		filepath.Join(*out, "study.md"), time.Since(start).Round(time.Second))
	return 0
}

func defaultCache() string {
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "semver-drift")
	}
	return ".cache"
}
