package analyze

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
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
