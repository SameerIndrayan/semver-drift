package analyze

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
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
	if n := srv.Hits["/example.com/shapes/@v/v1.0.0.zip"]; n != 1 {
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
	if n := srv.Hits["/example.com/shapes/@v/v1.1.0.zip"]; n != 2 {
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
