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
// out dependency download, say) first wait for the proxy to answer again
// (-wait-network) and are analysed again; any still failing get up to
// -retries more passes at the end.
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
	retries := fs.Int("retries", 3, "extra passes over pairs that failed for a network reason")
	retryWait := fs.Duration("retry-wait", 15*time.Minute, "pause before each retry pass")
	waitNet := fs.Duration("wait-network", 30*time.Minute, "after a network failure, wait up to this long for the proxy to answer, then redo the pair (0 disables)")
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
	var probe func(context.Context) error
	if *waitNet > 0 {
		urls := probeURLs(*proxyURL, *sumdb)
		probe = func(ctx context.Context) error {
			for _, u := range urls {
				if err := reachable(ctx, u); err != nil {
					fmt.Fprintf(stderr, "study: waiting for %s: %v\n", u, err)
					return err
				}
			}
			return nil
		}
	}
	start := time.Now()
	res, err := study.Run(ctx, a, mods, study.Options{
		Jobs:       *jobs,
		Forget:     a.Forget,
		Retries:    *retries,
		RetryWait:  *retryWait,
		Probe:      probe,
		MaxWait:    *waitNet,
		ProbeEvery: time.Minute,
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

// probeURLs lists the services a pair needs over the network: the proxy
// and, unless verification is off, the checksum database (the host is the
// database name, as the go command assumes when GOSUMDB gives no URL).
func probeURLs(proxyURL, gosumdb string) []string {
	urls := []string{proxyURL}
	f := strings.Fields(gosumdb)
	switch {
	case len(f) == 0:
		urls = append(urls, "https://sum.golang.org")
	case f[0] == "off":
	case len(f) > 1:
		urls = append(urls, f[1])
	default:
		urls = append(urls, "https://"+strings.SplitN(f[0], "+", 2)[0])
	}
	return urls
}

// reachable reports whether the proxy answers HTTP at all; any status
// code counts, because the question is whether the network path works.
func reachable(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	return nil
}

func defaultCache() string {
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "semver-drift")
	}
	return ".cache"
}
