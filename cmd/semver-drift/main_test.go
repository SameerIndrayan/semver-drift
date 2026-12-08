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

func fixtureServer(t *testing.T) string {
	fx := filepath.Join("..", "..", "testdata", "fixtures", "shapes")
	srv := testproxy.New(t, "example.com/shapes", []testproxy.Release{
		{Version: "v1.0.0", Dir: filepath.Join(fx, "v1.0.0"), Time: time.Now()},
		{Version: "v1.1.0", Dir: filepath.Join(fx, "v1.1.0"), Time: time.Now()},
	})
	return srv.URL
}

func TestDiffCommandText(t *testing.T) {
	url := fixtureServer(t)
	var out, errb bytes.Buffer
	code := run([]string{"diff", "-proxy", url, "-cache", t.TempDir(), "example.com/shapes", "v1.0.0", "v1.1.0"}, &out, &errb)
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
	url := fixtureServer(t)
	var out, errb bytes.Buffer
	run([]string{"diff", "-json", "-proxy", url, "-cache", t.TempDir(), "example.com/shapes", "v1.0.0", "v1.1.0"}, &out, &errb)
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
	url := fixtureServer(t)
	var out, errb bytes.Buffer
	if code := run([]string{"diff", "-proxy", url, "-cache", t.TempDir(), "example.com/shapes", "v1.0.0", "v9.9.9"}, &out, &errb); code != 3 {
		t.Errorf("missing release: exit %d, want 3", code)
	}
	if code := run([]string{"diff", "only-one-arg"}, &out, &errb); code != 2 {
		t.Errorf("usage: exit %d, want 2", code)
	}
	if code := run([]string{"nope"}, &out, &errb); code != 2 {
		t.Errorf("unknown command: exit %d", code)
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
