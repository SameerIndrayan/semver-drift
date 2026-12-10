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

	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/watch"
)

// now is swapped in tests so -since 48h is fixed
var now = time.Now

// parseSince takes rfc3339, a plain date or a duration back from now
func parseSince(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t, nil // midnight utc
	}
	if d, err := time.ParseDuration(s); err == nil && d > 0 {
		return now().UTC().Add(-d), nil
	}
	return time.Time{}, fmt.Errorf("-since %q: want RFC 3339 like 2026-12-01T00:00:00Z, a date like 2026-12-01 or a duration like 48h", s)
}

func runWatch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	since := fs.String("since", "", "read the index from this time on (required)")
	index := fs.String("index", watch.DefaultURL, "module index feed URL")
	samplePath := fs.String("sample", filepath.Join("data", "sample", "releases.json"), "release-history sample")
	limit := fs.Int("limit", watch.MaxLimit, "entries per index page (at most 2000)")
	maxPages := fs.Int("max-pages", 1000, "stop after this many pages (0 for no cap)")
	timeout := fs.Duration("timeout", 10*time.Minute, "overall time limit")
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *since == "" || fs.NArg() != 0 || *limit < 1 || *limit > watch.MaxLimit || *maxPages < 0 {
		fmt.Fprint(stderr, usageText)
		return 2
	}
	from, err := parseSince(*since)
	if err != nil {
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
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	c := proxy.New("") // no disk cache, the feed is read once
	feed := watch.Feed{URL: *index, Limit: *limit, MaxPages: *maxPages, Get: c.Get}
	feed.Progress = func(r watch.Result) {
		if r.Pages%25 == 0 { // a day of the feed is many pages so only every 25th
			fmt.Fprintf(stderr, "semver-drift: %d pages, %d versions, up to %s\n", r.Pages, r.Seen, r.Next.Format(time.RFC3339))
		}
	}
	res, err := feed.Read(ctx, from, watch.Sampled(mods))
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		if res.Pages > 0 {
			fmt.Fprintf(stderr, "semver-drift: read %d pages up to %s before that\n", res.Pages, res.Next.Format(time.RFC3339Nano))
		}
		return 2
	}
	if res.Partial {
		fmt.Fprintf(stderr, "semver-drift: stopped after -max-pages %d, carry on with -since %s\n", *maxPages, res.Next.Format(time.RFC3339Nano))
	}
	r := watch.NewReport(res, watch.Match(mods, res.Kept))
	if *asJSON {
		err = watch.JSON(stdout, r)
	} else {
		err = watch.Text(stdout, r)
	}
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	return 0
}
