package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/testproxy"
)

// fixtureServer starts a fake proxy and a fake checksum database that
// agrees with it, and returns the flags that point the command at both.
func fixtureServer(t *testing.T) []string {
	srv, db := fixtureServers(t)
	return []string{"-proxy", srv.URL, "-sumdb", db.GOSUMDB()}
}

func fixtureServers(t *testing.T) (*testproxy.Server, *testproxy.SumDB) {
	t.Setenv("GONOSUMDB", "")
	t.Setenv("GOPRIVATE", "")
	fx := filepath.Join("..", "..", "testdata", "fixtures", "shapes")
	srv := testproxy.New(t, "example.com/shapes", []testproxy.Release{
		{Version: "v1.0.0", Dir: filepath.Join(fx, "v1.0.0"), Time: time.Now()},
		{Version: "v1.1.0", Dir: filepath.Join(fx, "v1.1.0"), Time: time.Now()},
	})
	return srv, testproxy.NewSumDB(t, "sum.test", srv.GoSum)
}

func diffArgs(flags []string, rest ...string) []string {
	return append(append([]string{"diff"}, flags...), rest...)
}

func TestDiffCommandText(t *testing.T) {
	flags := fixtureServer(t)
	var out, errb bytes.Buffer
	code := run(diffArgs(flags, "-cache", t.TempDir(), "example.com/shapes", "v1.0.0", "v1.1.0"), &out, &errb)
	if code != 1 {
		t.Fatalf("exit %d, stderr %s", code, errb.String())
	}
	for _, want := range []string{
		"example.com/shapes v1.0.0 -> v1.1.0 (minor step): BREAKING",
		"Incompatible (5):",
		"  - units.Pi: changed from untyped float to float64",
		"Compatible (4):",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestDiffCommandJSON(t *testing.T) {
	flags := fixtureServer(t)
	var out, errb bytes.Buffer
	run(diffArgs(flags, "-json", "-cache", t.TempDir(), "example.com/shapes", "v1.0.0", "v1.1.0"), &out, &errb)
	var r struct {
		Status  string `json:"status"`
		Step    string `json:"step"`
		Changes []struct{ Symbol string }
	}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if r.Status != "breaking" || r.Step != "minor" || len(r.Changes) != 9 {
		t.Errorf("report = %+v", r)
	}
}

func TestDiffCommandUnknownAndUsage(t *testing.T) {
	flags := fixtureServer(t)
	var out, errb bytes.Buffer
	if code := run(diffArgs(flags, "-cache", t.TempDir(), "example.com/shapes", "v1.0.0", "v9.9.9"), &out, &errb); code != 3 {
		t.Errorf("missing release: exit %d, want 3", code)
	}
	if code := run([]string{"diff", "only-one-arg"}, &out, &errb); code != 2 {
		t.Errorf("usage: exit %d, want 2", code)
	}
	if code := run([]string{"nope"}, &out, &errb); code != 2 {
		t.Errorf("unknown command: exit %d", code)
	}
}

func TestDiffCommandChecksumMismatchExits3(t *testing.T) {
	srv, _ := fixtureServers(t)
	// A database that records another hash for v1.0.0 than the proxy serves.
	db := testproxy.NewSumDB(t, "sum.test", map[string]string{
		"example.com/shapes@v1.0.0": "example.com/shapes v1.0.0 h1:dDdS1VDUWaVm9EXvMoLbYAPYUPoUEaMzQfP8w3CBTB0=\n",
		"example.com/shapes@v1.1.0": srv.GoSum["example.com/shapes@v1.1.0"],
	})
	var out, errb bytes.Buffer
	code := run([]string{"diff", "-proxy", srv.URL, "-sumdb", db.GOSUMDB(), "-cache", t.TempDir(),
		"example.com/shapes", "v1.0.0", "v1.1.0"}, &out, &errb)
	if code != 3 {
		t.Fatalf("exit %d, want 3; stdout:\n%s", code, out.String())
	}
	if !strings.Contains(out.String(), "checksum mismatch for example.com/shapes@v1.0.0") {
		t.Errorf("output lacks the mismatch:\n%s", out.String())
	}
}

func TestDiffCommandSumdbOffAndBadValue(t *testing.T) {
	srv, _ := fixtureServers(t)
	var out, errb bytes.Buffer
	if code := run([]string{"diff", "-proxy", srv.URL, "-sumdb", "off", "-cache", t.TempDir(),
		"example.com/shapes", "v1.0.0", "v1.1.0"}, &out, &errb); code != 1 {
		t.Errorf("-sumdb off: exit %d, want 1; stderr %s", code, errb.String())
	}
	errb.Reset()
	if code := run([]string{"diff", "-sumdb", "sum.example.org", "example.com/shapes", "v1.0.0", "v1.1.0"}, &out, &errb); code != 2 {
		t.Errorf("unknown database without key: exit %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "needs its full verifier key") {
		t.Errorf("stderr = %q", errb.String())
	}
}

func TestServeRefusesNonLoopback(t *testing.T) {
	var errb bytes.Buffer
	if code := run([]string{"serve", "-addr", "0.0.0.0:7070"}, &bytes.Buffer{}, &errb); code != 2 {
		t.Errorf("exit %d", code)
	}
	if !strings.Contains(errb.String(), "only loopback") {
		t.Errorf("stderr = %q", errb.String())
	}
}
