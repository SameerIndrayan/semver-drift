package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/testproxy"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

func TestSampleModeOnFixtureProxy(t *testing.T) {
	fx := filepath.Join("..", "..", "testdata", "fixtures", "shapes")
	srv := testproxy.New(t, "example.com/shapes", []testproxy.Release{
		{Version: "v1.0.0", Dir: filepath.Join(fx, "v1.0.0"), Time: time.Now()},
		{Version: "v1.1.0", Dir: filepath.Join(fx, "v1.1.0"), Time: time.Now()},
	})
	ms := []sample.Module{{Module: "example.com/shapes", Pairs: []versions.Pair{{Old: "v1.0.0", New: "v1.1.0", Step: "minor"}}}}
	b, _ := json.Marshal(ms)
	path := filepath.Join(t.TempDir(), "releases.json")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"-sample", path, "-pairs", "5", "-n", "2", "-proxy", srv.URL}, &out, &out); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{
		`drew 1 pairs from`, // asked for 5, the sample only has 1
		"| example.com/shapes | v1.0.0..v1.1.0 | minor | breaking | 5 |", // 5 incompatible changes, worked out by hand in testdata/fixtures/shapes/README.md
		"pairs: 1 (1 breaking), cached runs per pair: 2",
		"| fetch |", "| load |", "| diff |", "| total |",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
}

func TestBadFlags(t *testing.T) {
	var out bytes.Buffer
	if err := run([]string{"-n", "0"}, &out, &out); err == nil {
		t.Error("-n 0 accepted")
	}
	if err := run([]string{"-real", "-sample", "x.json"}, &out, &out); err == nil {
		t.Error("-real with -sample accepted")
	}
	empty := filepath.Join(t.TempDir(), "empty.json")
	os.WriteFile(empty, []byte("[]"), 0o644)
	if err := run([]string{"-sample", empty}, &out, &out); err == nil || !strings.Contains(err.Error(), "no release pairs") {
		t.Errorf("empty sample: %v", err)
	}
}

func TestMsf(t *testing.T) {
	cases := map[time.Duration]string{
		40 * time.Microsecond:      "0.04",
		2500 * time.Microsecond:    "2.5",
		1234567 * time.Microsecond: "1235",
	}
	for d, want := range cases {
		if got := msf(d); got != want {
			t.Errorf("msf(%v) = %q, want %q", d, got, want)
		}
	}
}
