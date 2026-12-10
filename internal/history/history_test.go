package history

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/testproxy"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

// tallyModule serves the three hand-written releases of
// testdata/fixtures/tally from a fake proxy, and publication dates from a
// fake deps.dev, and returns the release history the CLI would build.
func tallyModule(t *testing.T) (sample.Module, *analyze.Analyzer, *testproxy.Server) {
	t.Helper()
	fx := filepath.Join("..", "..", "testdata", "fixtures", "tally")
	srv := testproxy.New(t, "example.com/tally", []testproxy.Release{
		{Version: "v1.0.0", Dir: filepath.Join(fx, "v1.0.0")},
		{Version: "v1.0.1", Dir: filepath.Join(fx, "v1.0.1")},
		{Version: "v1.1.0", Dir: filepath.Join(fx, "v1.1.0")},
	})
	dd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/v3/systems/go/packages/example.com%2Ftally" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"versions":[
			{"versionKey":{"version":"v1.0.0"},"publishedAt":"2024-01-10T09:00:00Z"},
			{"versionKey":{"version":"v1.0.1"},"publishedAt":"2024-02-20T09:00:00Z"},
			{"versionKey":{"version":"v1.1.0"},"publishedAt":"2024-03-30T09:00:00Z"}]}`)
	}))
	t.Cleanup(dd.Close)
	cache := t.TempDir()
	c := proxy.New(cache)
	c.BaseURL, c.DepsDevURL, c.MinGap = srv.URL, dd.URL, 0
	m := sample.History(context.Background(), c, "example.com/tally")
	if m.Error != "" {
		t.Fatal(m.Error)
	}
	return m, analyze.New(c, cache), srv
}

// The expected values are the hand-worked timeline in
// testdata/fixtures/tally/README.md.
func TestBuildFixtureTimeline(t *testing.T) {
	m, a, srv := tallyModule(t)
	tl, err := Build(context.Background(), a, m, Options{Jobs: 2})
	if err != nil {
		t.Fatal(err)
	}
	wantReleases := []sample.Release{
		{Version: "v1.0.0", Published: "2024-01-10T09:00:00Z"},
		{Version: "v1.0.1", Published: "2024-02-20T09:00:00Z"},
		{Version: "v1.1.0", Published: "2024-03-30T09:00:00Z"},
	}
	if !reflect.DeepEqual(tl.Releases, wantReleases) {
		t.Errorf("releases = %+v", tl.Releases)
	}
	if len(tl.Pairs) != 2 {
		t.Fatalf("%d pairs, want 2", len(tl.Pairs))
	}

	patch := tl.Pairs[0]
	if patch.Old != "v1.0.0" || patch.New != "v1.0.1" || patch.Step != versions.StepPatch ||
		patch.Status != drift.StatusCompatible || patch.Violation || len(patch.Changes) != 0 {
		t.Errorf("patch pair = %+v", patch)
	}

	minor := tl.Pairs[1]
	if minor.Old != "v1.0.1" || minor.New != "v1.1.0" || minor.Step != versions.StepMinor ||
		minor.Status != drift.StatusBreaking || !minor.Violation || minor.Incompatible != 1 || minor.Compatible != 2 {
		t.Errorf("minor pair = %+v", minor)
	}
	type change struct {
		sym      string
		kind     drift.Kind
		breaking bool
	}
	var got []change
	for _, c := range minor.Changes {
		got = append(got, change{c.Symbol, c.Kind, c.Breaking})
	}
	want := []change{
		{"(*Counter).Add", drift.KindSignatureChanged, true},
		{"(*Counter).Reset", drift.KindAdded, false},
		{"Sum", drift.KindAdded, false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("minor changes = %+v\nwant %+v", got, want)
	}

	wantSummary := Summary{
		Releases: 3, Violations: 1,
		Tally: Tally{Pairs: 2, Compatible: 1, Breaking: 1},
		Steps: map[versions.Step]*Tally{
			versions.StepPatch: {Pairs: 1, Compatible: 1},
			versions.StepMinor: {Pairs: 1, Breaking: 1},
		},
	}
	if !reflect.DeepEqual(tl.Summary, wantSummary) {
		t.Errorf("summary = %+v", tl.Summary)
	}
	// v1.0.1 is in both pairs but is downloaded once.
	for _, v := range []string{"v1.0.0", "v1.0.1", "v1.1.0"} {
		if n := srv.Hits("/example.com/tally/@v/" + v + ".zip"); n != 1 {
			t.Errorf("%s zip fetched %d times", v, n)
		}
	}
}

// fakeDiffer answers each pair after a delay and records how many calls
// were in flight at once.
type fakeDiffer struct {
	delay   func(old string) time.Duration
	status  func(old string) drift.Status
	mu      sync.Mutex
	running int
	peak    int
}

func (f *fakeDiffer) Diff(ctx context.Context, module, old, new string) (*drift.Report, analyze.Timing, error) {
	f.mu.Lock()
	f.running++
	if f.running > f.peak {
		f.peak = f.running
	}
	f.mu.Unlock()
	time.Sleep(f.delay(old))
	f.mu.Lock()
	f.running--
	f.mu.Unlock()
	if old == "bad" {
		return nil, analyze.Timing{}, errors.New("versions must be semantic versions")
	}
	r := &drift.Report{Module: module, Old: old, New: new, Status: f.status(old), Changes: []drift.Change{}}
	if r.Status == drift.StatusUnknown {
		r.Errors = []string{old + ": does not type-check"}
	}
	return r, analyze.Timing{}, nil
}

func moduleWith(vs ...string) sample.Module {
	m := sample.Module{Module: "example.com/m"}
	for _, v := range vs {
		m.Releases = append(m.Releases, sample.Release{Version: v})
	}
	m.Pairs = versions.Pairs(m.Module, vs)
	return m
}

func TestBuildKeepsReleaseOrderAndJobLimit(t *testing.T) {
	m := moduleWith("v0.1.0", "v0.2.0", "v1.0.0", "v1.0.1", "v1.1.0", "v1.2.0", "v1.2.1")
	idx := map[string]int{}
	for i, r := range m.Releases {
		idx[r.Version] = i
	}
	// Earlier pairs take longer, so they finish after later ones.
	f := &fakeDiffer{
		delay:  func(old string) time.Duration { return time.Duration(len(m.Releases)-idx[old]) * 5 * time.Millisecond },
		status: func(string) drift.Status { return drift.StatusCompatible },
	}
	var progress []int
	tl, err := Build(context.Background(), f, m, Options{Jobs: 3, Progress: func(done, total int, p Pair) {
		if total != 6 {
			t.Errorf("total = %d", total)
		}
		progress = append(progress, done)
	}})
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range tl.Pairs {
		if p.Old != m.Pairs[i].Old || p.New != m.Pairs[i].New || p.Step != m.Pairs[i].Step {
			t.Errorf("pair %d = %s..%s %s, want %+v", i, p.Old, p.New, p.Step, m.Pairs[i])
		}
	}
	if f.peak > 3 || f.peak < 2 {
		t.Errorf("peak concurrency %d, want 2 or 3 with Jobs 3", f.peak)
	}
	if !reflect.DeepEqual(progress, []int{1, 2, 3, 4, 5, 6}) {
		t.Errorf("progress = %v", progress)
	}
	// v0.1.0..v0.2.0 and v0.2.0..v1.0.0 are v0 steps; then patch, minor,
	// minor, patch.
	s := tl.Summary.Steps
	if s[versions.StepV0].Pairs != 2 || s[versions.StepPatch].Pairs != 2 || s[versions.StepMinor].Pairs != 2 || len(s) != 3 {
		t.Errorf("steps = v0 %+v patch %+v minor %+v (%d kinds)", s[versions.StepV0], s[versions.StepPatch], s[versions.StepMinor], len(s))
	}
}

func TestBuildOneJobRunsPairsOneAtATime(t *testing.T) {
	f := &fakeDiffer{
		delay:  func(string) time.Duration { return time.Millisecond },
		status: func(string) drift.Status { return drift.StatusCompatible },
	}
	if _, err := Build(context.Background(), f, moduleWith("v1.0.0", "v1.0.1", "v1.0.2", "v1.0.3"), Options{Jobs: 0}); err != nil {
		t.Fatal(err)
	}
	if f.peak != 1 {
		t.Errorf("peak concurrency %d with Jobs 0, want 1", f.peak)
	}
}

func TestBuildUnknownAndBreakingCounted(t *testing.T) {
	m := moduleWith("v0.9.0", "v1.0.0", "v1.0.1", "v1.1.0")
	f := &fakeDiffer{
		delay: func(string) time.Duration { return 0 },
		status: func(old string) drift.Status {
			switch old {
			case "v0.9.0":
				return drift.StatusBreaking // v0 step: breaking, not a violation
			case "v1.0.0":
				return drift.StatusUnknown
			}
			return drift.StatusBreaking // minor step: a violation
		},
	}
	tl, err := Build(context.Background(), f, m, Options{Jobs: 4})
	if err != nil {
		t.Fatal(err)
	}
	want := Summary{
		Releases: 4, Violations: 1,
		Tally: Tally{Pairs: 3, Breaking: 2, Unknown: 1},
		Steps: map[versions.Step]*Tally{
			versions.StepV0:    {Pairs: 1, Breaking: 1},
			versions.StepPatch: {Pairs: 1, Unknown: 1},
			versions.StepMinor: {Pairs: 1, Breaking: 1},
		},
	}
	if !reflect.DeepEqual(tl.Summary, want) {
		t.Errorf("summary = %+v", tl.Summary)
	}
	if tl.Pairs[0].Violation || !tl.Pairs[2].Violation {
		t.Errorf("violations = %v, %v", tl.Pairs[0].Violation, tl.Pairs[2].Violation)
	}
	if got := tl.Pairs[1].Errors; len(got) != 1 || got[0] != "v1.0.0: does not type-check" {
		t.Errorf("unknown pair errors = %v", got)
	}
}

func TestBuildErrors(t *testing.T) {
	f := &fakeDiffer{delay: func(string) time.Duration { return 0 }, status: func(string) drift.Status { return drift.StatusCompatible }}
	if _, err := Build(context.Background(), f, sample.Module{Module: "example.com/m", Error: "list example.com/m: not found"}, Options{}); err == nil ||
		!strings.Contains(err.Error(), "not found") {
		t.Errorf("list error: %v", err)
	}
	if _, err := Build(context.Background(), f, sample.Module{Module: "example.com/m"}, Options{}); err == nil ||
		!strings.Contains(err.Error(), "no tagged releases") {
		t.Errorf("no releases: %v", err)
	}
	m := sample.Module{Module: "example.com/m", Releases: []sample.Release{{Version: "v1.0.0"}},
		Pairs: []versions.Pair{{Old: "bad", New: "v1.0.0"}}}
	if _, err := Build(context.Background(), f, m, Options{}); err == nil || !strings.Contains(err.Error(), "bad..v1.0.0") {
		t.Errorf("differ error: %v", err)
	}
	// One release, no pairs: an empty but valid timeline.
	tl, err := Build(context.Background(), f, moduleWith("v1.0.0"), Options{})
	if err != nil || len(tl.Pairs) != 0 || tl.Summary.Releases != 1 {
		t.Errorf("single release: %+v, %v", tl, err)
	}
}

func TestFromReports(t *testing.T) {
	rep := func(old, new string, st drift.Status, changes ...drift.Change) *drift.Report {
		return &drift.Report{Module: "example.com/m", Old: old, New: new, Step: versions.Classify(old, new), Status: st, Changes: changes}
	}
	removed := drift.Change{Package: "example.com/m", Symbol: "F", Kind: drift.KindRemoved, Breaking: true}
	added := drift.Change{Package: "example.com/m", Symbol: "G", Kind: drift.KindAdded}
	tl := FromReports("example.com/m", []*drift.Report{
		rep("v0.9.0", "v0.10.0", drift.StatusBreaking, removed),       // v0 break, no promise
		rep("v1.0.0", "v1.1.0", drift.StatusBreaking, removed, added), // minor break, a violation
		rep("v1.1.0", "v1.1.1", drift.StatusCompatible),               // nil changes become []
		rep("v1.0.0", "v1.1.1", drift.StatusBreaking, removed),        // not consecutive, still a minor step
	})
	var vs []string
	for _, r := range tl.Releases {
		vs = append(vs, r.Version)
	}
	// five distinct versions in semver order, v0.9.0 before v0.10.0
	if want := []string{"v0.9.0", "v0.10.0", "v1.0.0", "v1.1.0", "v1.1.1"}; !reflect.DeepEqual(vs, want) {
		t.Errorf("releases = %v, want %v", vs, want)
	}
	p := tl.Pairs[1]
	if !p.Violation || p.Incompatible != 1 || p.Compatible != 1 || !p.FromStore || p.Step != versions.StepMinor {
		t.Errorf("minor pair = %+v", p)
	}
	if tl.Pairs[0].Violation || tl.Pairs[2].Changes == nil {
		t.Errorf("v0 pair %+v, patch pair changes %v", tl.Pairs[0], tl.Pairs[2].Changes)
	}
	// counted by hand: 4 pairs, 3 breaking, 1 compatible, 2 violations (both v1 minor breaks)
	s := tl.Summary
	if s.Releases != 5 || s.Pairs != 4 || s.Breaking != 3 || s.Compatible != 1 || s.Violations != 2 ||
		s.Steps[versions.StepMinor].Breaking != 2 || s.Steps[versions.StepV0].Breaking != 1 || s.Steps[versions.StepPatch].Compatible != 1 {
		t.Errorf("summary = %+v", s)
	}
	empty := FromReports("example.com/none", nil)
	if empty.Pairs == nil || empty.Releases == nil || empty.Summary.Pairs != 0 {
		t.Errorf("empty timeline = %+v", empty)
	}
}
