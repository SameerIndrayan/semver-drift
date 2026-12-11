package analyze

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"github.com/SameerIndrayan/semver-drift/internal/sumcheck"
	"github.com/SameerIndrayan/semver-drift/internal/testproxy"
)

func fixtureProxy(t *testing.T) (*Analyzer, *testproxy.Server) {
	t.Helper()
	fx := filepath.Join("..", "..", "testdata", "fixtures", "shapes")
	srv := testproxy.New(t, "example.com/shapes", []testproxy.Release{
		{Version: "v1.0.0", Dir: filepath.Join(fx, "v1.0.0"), Time: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Version: "v1.1.0", Dir: filepath.Join(fx, "v1.1.0"), Time: time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)},
	})
	cache := t.TempDir()
	c := proxy.New(cache)
	c.BaseURL = srv.URL
	c.MinGap = 0
	return New(c, cache), srv
}

func TestDiffEndToEnd(t *testing.T) {
	a, srv := fixtureProxy(t)
	r, tm, err := a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != drift.StatusBreaking || len(r.Breaking()) != 5 || len(r.Changes) != 9 {
		t.Fatalf("status=%s breaking=%d changes=%d errors=%v", r.Status, len(r.Breaking()), len(r.Changes), r.Errors)
	}
	if tm.Load <= 0 {
		t.Errorf("timing not recorded: %+v", tm)
	}
	// A second run is served from the disk and in-process caches.
	if _, _, err := a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if n := srv.Hits("/example.com/shapes/@v/v1.0.0.zip"); n != 1 {
		t.Errorf("zip fetched %d times, want 1", n)
	}
}

func TestDiffMissingVersionIsUnknown(t *testing.T) {
	a, _ := fixtureProxy(t)
	r, _, err := a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != drift.StatusUnknown || len(r.Errors) == 0 {
		t.Errorf("status=%s errors=%v", r.Status, r.Errors)
	}
}

func TestDiffRejectsBadVersions(t *testing.T) {
	a, _ := fixtureProxy(t)
	if _, _, err := a.Diff(context.Background(), "example.com/shapes", "1.0", "v1.1.0"); err == nil {
		t.Error("bad version accepted")
	}
}

func TestDiffRejectsPairsThatAreNotAnUpgrade(t *testing.T) {
	a, srv := fixtureProxy(t)
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.Store = st
	for _, p := range [][2]string{
		{"v1.1.0", "v1.0.0"}, // reversed, used to come back breaking with the removals turned around
		{"v1.0.0", "v1.0.0"}, // same version, nothing to compare
		{"v1.0", "v1.1"},     // short forms are valid semver but the proxy only serves full ones
		{"v1", "v1.1.0"},
		{"v1.0.0+meta", "v1.1.0"}, // build metadata, the proxy has no such zip
	} {
		r, _, err := a.Diff(context.Background(), "example.com/shapes", p[0], p[1])
		if err == nil {
			t.Errorf("%s -> %s: accepted, status %s", p[0], p[1], r.Status)
		}
	}
	if n := srv.TotalHits(); n != 0 {
		t.Errorf("%d proxy requests for pairs that are not an upgrade, want 0", n) // checked before any download
	}
	if reps, _ := st.List("example.com/shapes"); len(reps) != 0 {
		t.Errorf("%d reports stored, want 0", len(reps))
	}
}

// withSums attaches a verifier backed by a fake checksum database that
// holds the given go.sum records.
func withSums(t *testing.T, a *Analyzer, records map[string]string) *testproxy.SumDB {
	t.Helper()
	db := testproxy.NewSumDB(t, "sum.test", records)
	f := proxy.New("")
	f.MinGap = 0
	f.Sleep = func(time.Duration) {}
	v, err := sumcheck.New(db.GOSUMDB(), "", f, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.Sums = v
	return db
}

func TestDiffVerifiedAgainstChecksumDB(t *testing.T) {
	a, srv := fixtureProxy(t)
	withSums(t, a, srv.GoSum)
	r, _, err := a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != drift.StatusBreaking || len(r.Breaking()) != 5 || len(r.Errors) != 0 {
		t.Fatalf("status=%s breaking=%d errors=%v", r.Status, len(r.Breaking()), r.Errors)
	}
}

func TestDiffChecksumMismatchIsUnknown(t *testing.T) {
	a, srv := fixtureProxy(t)
	// The database records a different zip for v1.1.0 than the proxy serves,
	// as if the proxy had been tampered with after publication.
	const published = "h1:dDdS1VDUWaVm9EXvMoLbYAPYUPoUEaMzQfP8w3CBTB0="
	records := map[string]string{
		"example.com/shapes@v1.0.0": srv.GoSum["example.com/shapes@v1.0.0"],
		"example.com/shapes@v1.1.0": "example.com/shapes v1.1.0 " + published + "\n",
	}
	withSums(t, a, records)
	r, _, err := a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != drift.StatusUnknown || len(r.Changes) != 0 {
		t.Fatalf("status=%s changes=%d, want unknown with no changes", r.Status, len(r.Changes))
	}
	joined := strings.Join(r.Errors, "\n")
	if !strings.Contains(joined, "checksum mismatch for example.com/shapes@v1.1.0") ||
		!strings.Contains(joined, "sum.test records "+published) {
		t.Errorf("errors = %v", r.Errors)
	}
	// The bad zip was never extracted and was dropped from the download
	// cache, so the next run fetches it again.
	if _, err := os.Stat(filepath.Join(a.SrcDir, "example.com", "shapes@v1.1.0")); !os.IsNotExist(err) {
		t.Errorf("mismatched release was extracted: %v", err)
	}
	if _, _, err := a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if n := srv.Hits("/example.com/shapes/@v/v1.1.0.zip"); n != 2 {
		t.Errorf("v1.1.0 zip fetched %d times, want 2", n)
	}
}

func TestDiffChecksumDBOutageIsUnknown(t *testing.T) {
	a, srv := fixtureProxy(t)
	db := withSums(t, a, srv.GoSum)
	db.SetDown(true)
	r, _, err := a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != drift.StatusUnknown {
		t.Fatalf("status=%s, want unknown", r.Status)
	}
	joined := strings.Join(r.Errors, "\n")
	if !strings.Contains(joined, "cannot verify example.com/shapes@v1.0.0 against checksum database sum.test") ||
		!strings.Contains(joined, "HTTP 503") {
		t.Errorf("errors = %v", r.Errors)
	}
	// Once the database is back, the same analyzer verifies and diffs.
	db.SetDown(false)
	r, _, _ = a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if r.Status != drift.StatusBreaking {
		t.Errorf("after recovery status=%s errors=%v", r.Status, r.Errors)
	}
}

func TestDiffGONOSUMDBModuleIsNotLookedUp(t *testing.T) {
	a, srv := fixtureProxy(t)
	db := testproxy.NewSumDB(t, "sum.test", srv.GoSum)
	v, err := sumcheck.New(db.GOSUMDB(), "example.com", proxy.New(""), "")
	if err != nil {
		t.Fatal(err)
	}
	a.Sums = v
	r, _, _ := a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if r.Status != drift.StatusBreaking || len(db.Requests()) != 0 {
		t.Errorf("status=%s requests=%v", r.Status, db.Requests())
	}
}

// newWithStore returns an analyzer with its own empty download and source
// cache that shares the given report store, as a second process would.
func newWithStore(t *testing.T, srv *testproxy.Server, st *store.Store, logs *[]string) *Analyzer {
	t.Helper()
	cache := t.TempDir()
	c := proxy.New(cache)
	c.BaseURL = srv.URL
	c.MinGap = 0
	a := New(c, cache)
	a.Store = st
	a.Logf = func(f string, args ...any) { *logs = append(*logs, fmt.Sprintf(f, args...)) }
	return a
}

func hitTotal(srv *testproxy.Server) int { return srv.TotalHits() }

func TestDiffStoredReportSkipsAnalysis(t *testing.T) {
	_, srv := fixtureProxy(t)
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	var logs []string
	first, tm, _ := newWithStore(t, srv, st, &logs).Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if tm.FromStore || first.Status != drift.StatusBreaking {
		t.Fatalf("first run: from_store=%v status=%s", tm.FromStore, first.Status)
	}
	hits := hitTotal(srv)

	second := newWithStore(t, srv, st, &logs)
	r, tm, err := second.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if !tm.FromStore || tm.Fetch != 0 || tm.Load != 0 {
		t.Errorf("second run timing = %+v, want from store", tm)
	}
	if hitTotal(srv) != hits {
		t.Errorf("second run made %d proxy requests, want 0", hitTotal(srv)-hits)
	}
	if _, err := os.Stat(second.SrcDir); !os.IsNotExist(err) {
		t.Errorf("second run extracted sources: %v", err)
	}
	if !reflect.DeepEqual(r, first) {
		t.Errorf("stored report differs from the analysed one")
	}
	if len(logs) != 0 {
		t.Errorf("logs = %q", logs)
	}
}

func TestDiffCorruptStoredReportIsReanalysed(t *testing.T) {
	_, srv := fixtureProxy(t)
	st, _ := store.Open(t.TempDir())
	p, _ := st.Path("example.com/shapes", "v1.0.0", "v1.1.0")
	os.MkdirAll(filepath.Dir(p), 0o755)
	// What a write cut off by a crash or a full disk could leave.
	os.WriteFile(p, []byte(`{"format": 1, "key": "example.com/shapes@v1.0.0..v1.1.0", "report": {"mod`), 0o644)

	var logs []string
	r, tm, err := newWithStore(t, srv, st, &logs).Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if tm.FromStore || r.Status != drift.StatusBreaking || len(r.Breaking()) != 5 {
		t.Fatalf("from_store=%v status=%s breaking=%d", tm.FromStore, r.Status, len(r.Breaking()))
	}
	if n := srv.Hits("/example.com/shapes/@v/v1.0.0.zip"); n != 1 {
		t.Errorf("zip fetched %d times, want 1 (re-analysed)", n)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "re-analysing example.com/shapes@v1.0.0..v1.1.0") ||
		!strings.Contains(logs[0], "corrupt stored report") {
		t.Errorf("logs = %q", logs)
	}
	// The damaged file has been replaced by a good one.
	if got, err := st.Get("example.com/shapes", "v1.0.0", "v1.1.0"); err != nil || len(got.Breaking()) != 5 {
		t.Errorf("after re-analysis: %v, %v", got, err)
	}
}

func TestDiffUnknownIsNotStored(t *testing.T) {
	_, srv := fixtureProxy(t)
	st, _ := store.Open(t.TempDir())
	var logs []string
	a := newWithStore(t, srv, st, &logs)
	db := withSums(t, a, srv.GoSum)
	db.SetDown(true)
	r, _, _ := a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if r.Status != drift.StatusUnknown {
		t.Fatalf("status=%s, want unknown", r.Status)
	}
	if _, err := st.Get("example.com/shapes", "v1.0.0", "v1.1.0"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unknown result was stored: %v", err)
	}
	// The outage is over: the next run analyses and stores the pair.
	db.SetDown(false)
	r, tm, _ := a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
	if tm.FromStore || r.Status != drift.StatusBreaking {
		t.Fatalf("after recovery from_store=%v status=%s", tm.FromStore, r.Status)
	}
	if _, err := st.Get("example.com/shapes", "v1.0.0", "v1.1.0"); err != nil {
		t.Errorf("not stored after recovery: %v", err)
	}
}

// Several goroutines analysing pairs that share releases (as history does)
// must each get the full result, and every release must be downloaded once.
func TestDiffConcurrentCallsShareReleases(t *testing.T) {
	a, srv := fixtureProxy(t)
	const n = 8
	reports := make([]*drift.Report, n)
	errs := make([]error, n)
	done := make(chan int)
	for i := 0; i < n; i++ {
		go func(i int) {
			reports[i], _, errs[i] = a.Diff(context.Background(), "example.com/shapes", "v1.0.0", "v1.1.0")
			done <- i
		}(i)
	}
	for i := 0; i < n; i++ {
		<-done
	}
	for i := range reports {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if reports[i].Status != drift.StatusBreaking || len(reports[i].Breaking()) != 5 || len(reports[i].Changes) != 9 {
			t.Errorf("call %d: status=%s breaking=%d changes=%d", i, reports[i].Status, len(reports[i].Breaking()), len(reports[i].Changes))
		}
	}
	for _, v := range []string{"v1.0.0", "v1.1.0"} {
		if got := srv.Hits("/example.com/shapes/@v/" + v + ".zip"); got != 1 {
			t.Errorf("%s zip fetched %d times, want 1", v, got)
		}
	}
}

func TestForgetDropsLoadedReleaseButKeepsDownload(t *testing.T) {
	a, srv := fixtureProxy(t)
	ctx := context.Background()
	if _, _, err := a.Diff(ctx, "example.com/shapes", "v1.0.0", "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	a.Forget("example.com/shapes", "v1.0.0")
	a.mu.Lock()
	_, kept := a.surface["example.com/shapes@v1.1.0"]
	_, dropped := a.surface["example.com/shapes@v1.0.0"]
	a.mu.Unlock()
	if !kept || dropped {
		t.Fatalf("after Forget: v1.1.0 kept %v, v1.0.0 still loaded %v", kept, dropped)
	}
	// Loading it again uses the extracted copy: still one zip download.
	r, _, err := a.Diff(ctx, "example.com/shapes", "v1.0.0", "v1.1.0")
	if err != nil || r.Status != drift.StatusBreaking {
		t.Fatalf("second diff: %v %v", r, err)
	}
	if n := srv.Hits("/example.com/shapes/@v/v1.0.0.zip"); n != 1 {
		t.Errorf("zip fetched %d times, want 1", n)
	}
}

func TestSourceExtractsTheRelease(t *testing.T) {
	a, srv := fixtureProxy(t)
	dir, err := a.Source(context.Background(), "example.com/shapes", "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil || !strings.Contains(string(b), "module example.com/shapes") {
		t.Fatalf("go.mod in %s: %q %v", dir, b, err) // the module root, not the zip prefix dir above it
	}
	if _, err := a.Source(context.Background(), "example.com/shapes", "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if n := srv.Hits("/example.com/shapes/@v/v1.1.0.zip"); n != 1 {
		t.Errorf("zip fetched %d times, want 1", n) // second call reuses the download
	}
	if _, err := a.Source(context.Background(), "example.com/shapes", "v9.9.9"); err == nil {
		t.Error("missing release gave no error")
	}
}
