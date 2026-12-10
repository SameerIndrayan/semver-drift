// Package watch reads the go module index feed and finds new release pairs of sampled modules
package watch

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

// DefaultURL is the public feed of every version the module proxy has seen
const DefaultURL = "https://index.golang.org/index"

// MaxLimit is the largest page the index serves
const MaxLimit = 2000

// Entry is one line of the feed
type Entry struct {
	Path      string    `json:"Path"`
	Version   string    `json:"Version"`
	Timestamp time.Time `json:"Timestamp"`
}

// Feed pages through the index
type Feed struct {
	URL      string                                                // index endpoint, empty means DefaultURL
	Limit    int                                                   // entries per page, 0 means MaxLimit
	MaxPages int                                                   // stop after this many pages, 0 means no cap
	Get      func(ctx context.Context, url string) ([]byte, error) // http get, the proxy client passes its retrying one
	Progress func(r Result)                                        // called after each page, nil for quiet
}

// Result is what one read of the feed saw
type Result struct {
	Since   time.Time `json:"since"`
	Next    time.Time `json:"next"` // pass this as -since to carry on, it is inclusive so the last entries come again
	Pages   int       `json:"pages"`
	Seen    int       `json:"seen"`    // distinct path@version lines read
	Kept    []Entry   `json:"-"`       // the entries keep said yes to
	Partial bool      `json:"partial"` // true when MaxPages stopped the read before the end of the feed
}

// Read pages the feed from since to the end and keeps the entries keep likes
func (f *Feed) Read(ctx context.Context, since time.Time, keep func(Entry) bool) (Result, error) {
	base := f.URL
	if base == "" {
		base = DefaultURL
	}
	limit := f.Limit
	if limit <= 0 || limit > MaxLimit {
		limit = MaxLimit
	}
	res := Result{Since: since, Next: since}
	cursor := since
	var edge map[string]bool // path@version lines at the cursor timestamp already counted on the last page
	for {
		if f.MaxPages > 0 && res.Pages >= f.MaxPages {
			res.Partial = true
			return res, nil
		}
		q := url.Values{}
		q.Set("since", cursor.UTC().Format(time.RFC3339Nano))
		q.Set("limit", strconv.Itoa(limit))
		body, err := f.Get(ctx, base+"?"+q.Encode())
		if err != nil {
			return res, err
		}
		page, err := parse(body)
		if err != nil {
			return res, fmt.Errorf("index page %d: %w", res.Pages+1, err)
		}
		res.Pages++
		nextEdge := map[string]bool{}
		last := cursor
		for _, e := range page {
			if e.Timestamp.Before(cursor) {
				return res, fmt.Errorf("index page %d: entry %s@%s at %s is before since %s", res.Pages, e.Path, e.Version, e.Timestamp.Format(time.RFC3339Nano), cursor.Format(time.RFC3339Nano))
			}
			key := e.Path + "@" + e.Version
			if e.Timestamp.Equal(cursor) && edge[key] {
				continue // since is inclusive so the tail of the last page shows up again
			}
			if e.Timestamp.After(last) {
				last = e.Timestamp
				nextEdge = map[string]bool{} // a later timestamp starts a new edge
			}
			if e.Timestamp.Equal(last) {
				nextEdge[key] = true
			}
			res.Seen++
			if keep == nil || keep(e) {
				res.Kept = append(res.Kept, e)
			}
		}
		res.Next = last
		if f.Progress != nil {
			f.Progress(res)
		}
		if len(page) < limit {
			return res, nil // a short page is the end of the feed
		}
		if last.Equal(cursor) {
			return res, fmt.Errorf("index: a full page of %d entries all at %s, raise -limit to get past it", limit, cursor.Format(time.RFC3339Nano))
		}
		cursor = last
		edge = nextEdge
	}
}

// parse reads one page, one json object per line
func parse(body []byte) ([]Entry, error) {
	var out []Entry
	sc := bufio.NewScanner(bytes.NewReader(body))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for n := 1; sc.Scan(); n++ {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(line, &e); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		if e.Path == "" || e.Version == "" || e.Timestamp.IsZero() {
			return nil, fmt.Errorf("line %d: missing Path, Version or Timestamp", n)
		}
		out = append(out, e)
	}
	return out, sc.Err()
}

// NewPair is a release pair the sample did not have
type NewPair struct {
	Module    string        `json:"module"`
	Old       string        `json:"old"`
	New       string        `json:"new"`
	Step      versions.Step `json:"step"`
	Published time.Time     `json:"published"` // index time of the newer side, or of the older side when only that one is new
}

// Changes is the sample against the feed
type Changes struct {
	Releases []Entry   `json:"releases"` // new tagged releases of sampled modules
	Pairs    []NewPair `json:"pairs"`    // consecutive pairs that exist only with the new releases in
	Replaced []Pair    `json:"replaced"` // sample pairs a back port split in two
}

// Pair is a sample pair with its module
type Pair struct {
	Module string `json:"module"`
	versions.Pair
}

// Sampled returns a keep func for Feed.Read that says yes to paths in the sample
func Sampled(mods []sample.Module) func(Entry) bool {
	in := map[string]bool{}
	for _, m := range mods {
		in[m.Module] = true
	}
	return func(e Entry) bool { return in[e.Path] }
}

// Match lists the new releases and pairs the feed entries bring to the sample
func Match(mods []sample.Module, entries []Entry) Changes {
	byPath := map[string][]Entry{}
	for _, e := range entries {
		byPath[e.Path] = append(byPath[e.Path], e)
	}
	ch := Changes{Releases: []Entry{}, Pairs: []NewPair{}, Replaced: []Pair{}}
	for _, m := range mods {
		feed := byPath[m.Module]
		if len(feed) == 0 {
			continue
		}
		known := map[string]bool{}
		var all []string
		for _, r := range m.Releases {
			known[r.Version] = true
			all = append(all, r.Version)
		}
		when := map[string]time.Time{}
		var raw []string
		for _, e := range feed {
			raw = append(raw, e.Version)
			if known[e.Version] {
				continue // the index can list a version again, the sample already has it
			}
			if t, ok := when[e.Version]; !ok || e.Timestamp.Before(t) {
				when[e.Version] = e.Timestamp // first time the index saw it
			}
		}
		for _, v := range versions.Releases(m.Module, raw, nil) { // drops pre releases pseudo versions +incompatible and other majors
			if known[v] {
				continue
			}
			ch.Releases = append(ch.Releases, Entry{Path: m.Module, Version: v, Timestamp: when[v]})
			all = append(all, v)
		}
		old := versions.Pairs(m.Module, versions.Releases(m.Module, versionsOf(m), nil))
		before := pairSet(old)
		after := versions.Pairs(m.Module, versions.Releases(m.Module, all, nil))
		afterSet := pairSet(after)
		for _, p := range after {
			if before[p] {
				continue
			}
			t, ok := when[p.New]
			if !ok {
				t = when[p.Old] // a back port below the newest known release, the old side is the new one
			}
			ch.Pairs = append(ch.Pairs, NewPair{Module: m.Module, Old: p.Old, New: p.New, Step: p.Step, Published: t})
		}
		for _, p := range old {
			if !afterSet[p] {
				ch.Replaced = append(ch.Replaced, Pair{Module: m.Module, Pair: p})
			}
		}
	}
	sort.SliceStable(ch.Releases, func(i, j int) bool { return ch.Releases[i].Timestamp.Before(ch.Releases[j].Timestamp) })
	return ch
}

func versionsOf(m sample.Module) []string {
	out := make([]string, len(m.Releases))
	for i, r := range m.Releases {
		out[i] = r.Version
	}
	return out
}

func pairSet(ps []versions.Pair) map[versions.Pair]bool {
	out := map[versions.Pair]bool{}
	for _, p := range ps {
		out[p] = true
	}
	return out
}
