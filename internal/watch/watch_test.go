package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

// fakeIndex serves entries like index.golang.org does, since is inclusive and the page is the first limit entries from it
type fakeIndex struct {
	entries []Entry // sorted by timestamp
	mu      sync.Mutex
	queries []string // since values asked for, in order
	fail429 int      // answer this many requests with 429 first
}

func (f *fakeIndex) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail429 > 0 {
		f.fail429--
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	since, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("since"))
	if err != nil {
		http.Error(w, "bad since", http.StatusBadRequest)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	f.queries = append(f.queries, r.URL.Query().Get("since"))
	n := 0
	for _, e := range f.entries {
		if e.Timestamp.Before(since) || n == limit {
			continue
		}
		b, _ := json.Marshal(e)
		fmt.Fprintf(w, "%s\n", b)
		n++
	}
}

func ts(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t
}

func client(srvURL string) *Feed {
	c := proxy.New("")
	c.MinGap = 0
	c.Sleep = func(time.Duration) {} // no real waiting in backoff
	return &Feed{URL: srvURL + "/index", Get: c.Get}
}

// seven entries, two pairs of them share a timestamp so a page cut can land in the middle of a tie
var feedEntries = []Entry{
	{"example.com/a", "v1.0.1", ts("2026-12-01T00:00:01Z")},
	{"example.com/b", "v0.3.0", ts("2026-12-01T00:00:02Z")},
	{"example.com/c", "v2.0.0", ts("2026-12-01T00:00:02Z")},
	{"example.com/a", "v1.1.0", ts("2026-12-01T00:00:03Z")},
	{"example.com/d", "v1.0.0", ts("2026-12-01T00:00:04Z")},
	{"example.com/e", "v1.0.0", ts("2026-12-01T00:00:04Z")},
	{"example.com/f", "v0.0.1", ts("2026-12-01T00:00:05Z")},
}

func keys(es []Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Path+"@"+e.Version)
	}
	return out
}

func TestReadPagesThroughTiesWithoutRepeats(t *testing.T) {
	fi := &fakeIndex{entries: feedEntries}
	srv := httptest.NewServer(fi)
	defer srv.Close()
	f := client(srv.URL)
	f.Limit = 3
	res, err := f.Read(context.Background(), ts("2026-12-01T00:00:00Z"), nil)
	if err != nil {
		t.Fatal(err)
	}
	// worked by hand with limit 3
	// page 1 since :00 -> a@1.0.1 b c, full, cursor :02 edge {b c}
	// page 2 since :02 -> b c skipped, a@1.1.0, full, cursor :03 edge {a@1.1.0}
	// page 3 since :03 -> a@1.1.0 skipped, d e, full, cursor :04 edge {d e}
	// page 4 since :04 -> d e skipped, f, full, cursor :05 edge {f}
	// page 5 since :05 -> f skipped, one line so short page, done
	wantQ := []string{"2026-12-01T00:00:00Z", "2026-12-01T00:00:02Z", "2026-12-01T00:00:03Z", "2026-12-01T00:00:04Z", "2026-12-01T00:00:05Z"}
	if !reflect.DeepEqual(fi.queries, wantQ) {
		t.Errorf("queries %v, want %v", fi.queries, wantQ)
	}
	if res.Pages != 5 || res.Seen != 7 || res.Partial {
		t.Errorf("pages %d seen %d partial %v, want 5 7 false", res.Pages, res.Seen, res.Partial)
	}
	if !res.Next.Equal(ts("2026-12-01T00:00:05Z")) {
		t.Errorf("next %v", res.Next)
	}
	if got, want := keys(res.Kept), keys(feedEntries); !reflect.DeepEqual(got, want) {
		t.Errorf("kept %v, want %v", got, want)
	}
}

func TestReadSinceMidFeedAndKeep(t *testing.T) {
	srv := httptest.NewServer(&fakeIndex{entries: feedEntries})
	defer srv.Close()
	f := client(srv.URL)
	f.Limit = 3
	only := func(e Entry) bool { return e.Path == "example.com/a" || e.Path == "example.com/f" }
	res, err := f.Read(context.Background(), ts("2026-12-01T00:00:03Z"), only)
	if err != nil {
		t.Fatal(err)
	}
	// since :03 limit 3
	// page 1 -> a@1.1.0 d e, full, cursor :04 edge {d e}
	// page 2 -> d e skipped, f, full, cursor :05 edge {f}
	// page 3 -> f skipped, short page, done
	// seen a@1.1.0 d e f, kept the a and f lines
	if res.Pages != 3 || res.Seen != 4 {
		t.Errorf("pages %d seen %d, want 3 4", res.Pages, res.Seen)
	}
	if got, want := keys(res.Kept), []string{"example.com/a@v1.1.0", "example.com/f@v0.0.1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("kept %v, want %v", got, want)
	}
}

func TestReadFullPageOfOneTimestampErrors(t *testing.T) {
	srv := httptest.NewServer(&fakeIndex{entries: feedEntries})
	defer srv.Close()
	f := client(srv.URL)
	f.Limit = 2
	// page 1 since :00 -> a@1.0.1 b, cursor :02 edge {b}
	// page 2 since :02 -> b c, both at :02 and the page is full, asking again gives the same two lines
	res, err := f.Read(context.Background(), ts("2026-12-01T00:00:00Z"), nil)
	if err == nil {
		t.Fatal("want an error for a page stuck on one timestamp")
	}
	if res.Pages != 2 || res.Seen != 3 {
		t.Errorf("pages %d seen %d, want 2 3", res.Pages, res.Seen)
	}
}

func TestReadRetries429AndStopsAtMaxPages(t *testing.T) {
	fi := &fakeIndex{entries: feedEntries, fail429: 2}
	srv := httptest.NewServer(fi)
	defer srv.Close()
	f := client(srv.URL)
	f.Limit = 3
	f.MaxPages = 2
	res, err := f.Read(context.Background(), ts("2026-12-01T00:00:00Z"), nil)
	if err != nil {
		t.Fatal(err)
	}
	// two 429s are retried by the proxy client, then pages 1 and 2 from the first test, then the cap
	if !res.Partial || res.Pages != 2 || res.Seen != 4 || !res.Next.Equal(ts("2026-12-01T00:00:03Z")) {
		t.Errorf("partial %v pages %d seen %d next %v, want true 2 4 :03", res.Partial, res.Pages, res.Seen, res.Next)
	}
}

func TestReadEmptyFeedAndBadLines(t *testing.T) {
	srv := httptest.NewServer(&fakeIndex{})
	defer srv.Close()
	f := client(srv.URL)
	since := ts("2026-12-01T00:00:00Z")
	res, err := f.Read(context.Background(), since, nil)
	if err != nil || res.Pages != 1 || res.Seen != 0 || !res.Next.Equal(since) {
		t.Errorf("empty feed: %+v %v", res, err)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, `{"Path":"example.com/a","Version":"v1.0.0","Timestamp":"2026-12-01T00:00:01Z"}`)
		fmt.Fprintln(w, `not json`)
	}))
	defer bad.Close()
	if _, err := client(bad.URL).Read(context.Background(), since, nil); err == nil {
		t.Error("want an error for a line that is not json")
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	defer gone.Close()
	if _, err := client(gone.URL).Read(context.Background(), since, nil); err == nil {
		t.Error("want an error for a 404")
	}
}

func rel(vs ...string) []sample.Release {
	var out []sample.Release
	for _, v := range vs {
		out = append(out, sample.Release{Version: v})
	}
	return out
}

func TestMatchWorkedByHand(t *testing.T) {
	mods := []sample.Module{
		{Module: "example.com/a", Releases: rel("v1.0.0", "v1.1.0", "v1.2.0")},
		{Module: "example.com/b/v2", Releases: rel("v2.0.0")},
		{Module: "example.com/c", Releases: rel()},
		{Module: "example.com/quiet", Releases: rel("v1.0.0", "v1.0.1")},
	}
	feed := []Entry{
		{"example.com/a", "v1.2.0", ts("2026-12-02T00:00:00Z")},              // already in the sample, the index lists it again
		{"example.com/a", "v1.1.1", ts("2026-12-03T00:00:00Z")},              // back port under v1.2.0
		{"example.com/a", "v1.3.0-rc.1", ts("2026-12-04T00:00:00Z")},         // pre release, dropped
		{"example.com/a", "v1.3.0", ts("2026-12-05T00:00:00Z")},              // new top release
		{"example.com/a", "v2.0.0+incompatible", ts("2026-12-05T01:00:00Z")}, // not on this path's line
		{"example.com/b/v2", "v2.0.1", ts("2026-12-06T00:00:00Z")},
		{"example.com/b/v2", "v3.0.0", ts("2026-12-06T00:00:01Z")},                          // wrong major for /v2
		{"example.com/c", "v0.1.0", ts("2026-12-07T00:00:00Z")},                             // first release, nothing to pair with
		{"example.com/c", "v0.0.0-20261207000000-abcdefabcdef", ts("2026-12-07T00:00:01Z")}, // pseudo version, dropped
		{"example.com/notsampled", "v1.0.1", ts("2026-12-08T00:00:00Z")},
	}
	ch := Match(mods, feed)
	// a: known 1.0.0 1.1.0 1.2.0 plus 1.1.1 and 1.3.0
	// before 1.0.0..1.1.0 1.1.0..1.2.0, after 1.0.0..1.1.0 1.1.0..1.1.1 1.1.1..1.2.0 1.2.0..1.3.0
	// new 1.1.0..1.1.1 patch, 1.1.1..1.2.0 minor (dated by 1.1.1), 1.2.0..1.3.0 minor, replaced 1.1.0..1.2.0
	// b/v2: 2.0.0..2.0.1 patch, c: one release no pair, quiet: nothing in the feed
	wantRel := []string{"example.com/a@v1.1.1", "example.com/a@v1.3.0", "example.com/b/v2@v2.0.1", "example.com/c@v0.1.0"}
	if got := keys(ch.Releases); !reflect.DeepEqual(got, wantRel) {
		t.Errorf("releases %v, want %v", got, wantRel)
	}
	want := []NewPair{
		{"example.com/a", "v1.1.0", "v1.1.1", versions.StepPatch, ts("2026-12-03T00:00:00Z")},
		{"example.com/a", "v1.1.1", "v1.2.0", versions.StepMinor, ts("2026-12-03T00:00:00Z")},
		{"example.com/a", "v1.2.0", "v1.3.0", versions.StepMinor, ts("2026-12-05T00:00:00Z")},
		{"example.com/b/v2", "v2.0.0", "v2.0.1", versions.StepPatch, ts("2026-12-06T00:00:00Z")},
	}
	if !reflect.DeepEqual(ch.Pairs, want) {
		t.Errorf("pairs\n got %+v\nwant %+v", ch.Pairs, want)
	}
	wantGone := []Pair{{Module: "example.com/a", Pair: versions.Pair{Old: "v1.1.0", New: "v1.2.0", Step: versions.StepMinor}}}
	if !reflect.DeepEqual(ch.Replaced, wantGone) {
		t.Errorf("replaced %+v, want %+v", ch.Replaced, wantGone)
	}
}

func TestSampledKeep(t *testing.T) {
	keep := Sampled([]sample.Module{{Module: "example.com/a"}})
	if !keep(Entry{Path: "example.com/a"}) || keep(Entry{Path: "example.com/ab"}) {
		t.Error("keep should match whole paths only")
	}
}
