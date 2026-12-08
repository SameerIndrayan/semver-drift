package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/testproxy"
)

// TestMain lets a test start this command as a separate process: the test
// binary runs itself again with SEMVER_DRIFT_RUN_MAIN=1 and the command's
// arguments.
func TestMain(m *testing.M) {
	if os.Getenv("SEMVER_DRIFT_RUN_MAIN") == "1" {
		os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

// runProcess runs the command in a new process and returns its exit code,
// stdout and stderr.
func runProcess(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "SEMVER_DRIFT_RUN_MAIN=1")
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), out.String(), errb.String()
}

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

func TestDiffSecondProcessReadsStoredReport(t *testing.T) {
	srv, db := fixtureServers(t)
	reports := t.TempDir()
	pair := []string{"example.com/shapes", "v1.0.0", "v1.1.0"}

	code, first, stderr := runProcess(t, append([]string{"diff", "-json", "-proxy", srv.URL, "-sumdb", db.GOSUMDB(),
		"-cache", t.TempDir(), "-store", reports}, pair...)...)
	if code != 1 || strings.Contains(stderr, "stored report") {
		t.Fatalf("first process: exit %d, stderr %s", code, stderr)
	}

	// The second process gets an empty download cache and a proxy that is
	// no longer running: any attempt to analyse would end in "unknown"
	// (exit 3). It must answer from the store alone.
	dead := httptest.NewServer(nil)
	dead.Close()
	code, second, stderr := runProcess(t, append([]string{"diff", "-json", "-proxy", dead.URL, "-sumdb", "off",
		"-cache", t.TempDir(), "-store", reports}, pair...)...)
	if code != 1 {
		t.Fatalf("second process: exit %d, stderr %s", code, stderr)
	}
	if second != first {
		t.Errorf("second process printed another report:\n%s\nfirst:\n%s", second, first)
	}
	wantPath := filepath.Join(reports, "example.com", "shapes", "@pairs", "v1.0.0..v1.1.0.json")
	if !strings.Contains(stderr, "stored report "+wantPath) {
		t.Errorf("stderr = %q", stderr)
	}

	// A damaged file is analysed again by the next process and replaced.
	b, err := os.ReadFile(wantPath)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(wantPath, b[:len(b)/3], 0o644)
	code, third, stderr := runProcess(t, append([]string{"diff", "-json", "-proxy", srv.URL, "-sumdb", db.GOSUMDB(),
		"-cache", t.TempDir(), "-store", reports}, pair...)...)
	if code != 1 || third != first {
		t.Fatalf("third process: exit %d, stderr %s", code, stderr)
	}
	if !strings.Contains(stderr, "re-analysing example.com/shapes@v1.0.0..v1.1.0") || !strings.Contains(stderr, "corrupt stored report") {
		t.Errorf("stderr = %q", stderr)
	}
	if b2, _ := os.ReadFile(wantPath); !bytes.Equal(b2, b) {
		t.Errorf("file not restored:\n%s", b2)
	}
}

func TestDiffStoreOff(t *testing.T) {
	flags := fixtureServer(t)
	cache := t.TempDir()
	var out, errb bytes.Buffer
	if code := run(diffArgs(flags, "-cache", cache, "-store", "off", "example.com/shapes", "v1.0.0", "v1.1.0"), &out, &errb); code != 1 {
		t.Fatalf("exit %d, stderr %s", code, errb.String())
	}
	if _, err := os.Stat(filepath.Join(cache, "reports")); !os.IsNotExist(err) {
		t.Errorf("-store off still wrote reports: %v", err)
	}
	if code := run(diffArgs(flags, "-cache", cache, "example.com/shapes", "v1.0.0", "v1.1.0"), &out, &errb); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(cache, "reports", "example.com", "shapes", "@pairs", "v1.0.0..v1.1.0.json")); err != nil {
		t.Errorf("default store not under the cache: %v", err)
	}
}
