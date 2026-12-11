package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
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

func TestDiffCommandRefusesPairsThatAreNotAnUpgrade(t *testing.T) {
	flags := fixtureServer(t)
	for _, p := range [][2]string{{"v1.1.0", "v1.0.0"}, {"v1.0.0", "v1.0.0"}, {"v1.0", "v1.1"}} {
		var out, errb bytes.Buffer
		code := run(diffArgs(flags, "-cache", t.TempDir(), "-store", t.TempDir(), "example.com/shapes", p[0], p[1]), &out, &errb)
		if code != 2 || out.Len() != 0 {
			t.Errorf("%s -> %s: exit %d, stdout %q, want exit 2 and no report", p[0], p[1], code, out.String()) // 1 or 3 would read as a verdict
		}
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

// tallyServers serves the three releases of testdata/fixtures/tally from a
// fake proxy and a checksum database that agrees with it, and returns the
// flags that point the command at both, with deps.dev turned off.
func tallyServers(t *testing.T) []string {
	t.Setenv("GONOSUMDB", "")
	t.Setenv("GOPRIVATE", "")
	fx := filepath.Join("..", "..", "testdata", "fixtures", "tally")
	srv := testproxy.New(t, "example.com/tally", []testproxy.Release{
		{Version: "v1.0.0", Dir: filepath.Join(fx, "v1.0.0")},
		{Version: "v1.0.1", Dir: filepath.Join(fx, "v1.0.1")},
		{Version: "v1.1.0", Dir: filepath.Join(fx, "v1.1.0")},
	})
	db := testproxy.NewSumDB(t, "sum.test", srv.GoSum)
	return []string{"-proxy", srv.URL, "-sumdb", db.GOSUMDB(), "-depsdev", "off"}
}

// The timeline worked out by hand in testdata/fixtures/tally/README.md.
const tallyTimeline = `example.com/tally: 3 releases, 2 pairs

  v1.0.0
    |  patch  compatible
  v1.0.1
    |  minor  BREAKING  1 incompatible, 2 compatible changes  <- semver violation
    |    - (*Counter).Add: changed from func(int) to func(int64)
  v1.1.0

2 pairs: 1 compatible, 1 breaking, 0 unknown; 1 semver violation
  patch  1 pair: 1 compatible, 0 breaking, 0 unknown
  minor  1 pair: 0 compatible, 1 breaking, 0 unknown
`

func TestHistoryCommandText(t *testing.T) {
	flags := tallyServers(t)
	cache := t.TempDir()
	args := append(append([]string{"history"}, flags...), "-cache", cache, "-jobs", "2", "example.com/tally")
	var out, errb bytes.Buffer
	if code := run(args, &out, &errb); code != 1 {
		t.Fatalf("exit %d, want 1 (a breaking pair); stderr %s", code, errb.String())
	}
	if out.String() != tallyTimeline {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), tallyTimeline)
	}
	for _, want := range []string{
		"example.com/tally: 3 releases, 2 pairs to analyse with 2 jobs",
		"v1.0.0..v1.0.1 patch compatible\n",
		"v1.0.1..v1.1.0 minor breaking\n",
		"[2/2]",
	} {
		if !strings.Contains(errb.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, errb.String())
		}
	}

	// A second run reads both pairs from the report store and prints the
	// same timeline.
	out.Reset()
	errb.Reset()
	if code := run(args, &out, &errb); code != 1 || out.String() != tallyTimeline {
		t.Fatalf("second run: exit %d\n%s", code, out.String())
	}
	if n := strings.Count(errb.String(), "(stored)"); n != 2 {
		t.Errorf("%d pairs read from the store, want 2:\n%s", n, errb.String())
	}
}

func TestHistoryCommandJSON(t *testing.T) {
	flags := tallyServers(t)
	args := append(append([]string{"history", "-json"}, flags...), "-cache", t.TempDir(), "example.com/tally")
	var out, errb bytes.Buffer
	if code := run(args, &out, &errb); code != 1 {
		t.Fatalf("exit %d, stderr %s", code, errb.String())
	}
	var tl struct {
		Module   string
		Releases []struct{ Version string }
		Pairs    []struct {
			Old, New, Step, Status string
			Violation              bool
			Incompatible           int `json:"incompatible_changes"`
			Compatible             int `json:"compatible_changes"`
			Changes                []struct{ Symbol, Kind string }
		}
		Summary struct {
			Releases, Pairs, Compatible, Breaking, Unknown, Violations int
			Steps                                                      map[string]struct{ Pairs, Breaking int }
		}
	}
	if err := json.Unmarshal(out.Bytes(), &tl); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if tl.Module != "example.com/tally" || len(tl.Releases) != 3 || len(tl.Pairs) != 2 {
		t.Fatalf("timeline = %+v", tl)
	}
	p0, p1 := tl.Pairs[0], tl.Pairs[1]
	if p0.Old != "v1.0.0" || p0.Step != "patch" || p0.Status != "compatible" || len(p0.Changes) != 0 {
		t.Errorf("pair 0 = %+v", p0)
	}
	if p1.Old != "v1.0.1" || p1.New != "v1.1.0" || p1.Step != "minor" || p1.Status != "breaking" || !p1.Violation ||
		p1.Incompatible != 1 || p1.Compatible != 2 || len(p1.Changes) != 3 || p1.Changes[0].Kind != "signature-changed" {
		t.Errorf("pair 1 = %+v", p1)
	}
	s := tl.Summary
	if s.Releases != 3 || s.Pairs != 2 || s.Compatible != 1 || s.Breaking != 1 || s.Unknown != 0 || s.Violations != 1 ||
		s.Steps["patch"].Pairs != 1 || s.Steps["minor"].Breaking != 1 || len(s.Steps) != 2 {
		t.Errorf("summary = %+v", s)
	}
}

func TestHistoryCommandErrors(t *testing.T) {
	flags := tallyServers(t)
	var out, errb bytes.Buffer
	// A module the proxy does not have: the release list cannot be read.
	if code := run(append(append([]string{"history"}, flags...), "-cache", t.TempDir(), "example.com/absent"), &out, &errb); code != 2 {
		t.Errorf("unknown module: exit %d, want 2", code)
	}
	if !strings.Contains(errb.String(), "list example.com/absent") {
		t.Errorf("stderr = %q", errb.String())
	}
	if code := run([]string{"history", "-jobs", "0", "example.com/tally"}, &out, &errb); code != 2 {
		t.Errorf("-jobs 0: exit %d, want 2", code)
	}
	if code := run([]string{"history"}, &out, &errb); code != 2 {
		t.Errorf("no module: exit %d, want 2", code)
	}
}

func TestHistoryCommandUnknownExits3(t *testing.T) {
	fx := filepath.Join("..", "..", "testdata", "fixtures", "broken")
	srv := testproxy.New(t, "example.com/broken", []testproxy.Release{
		{Version: "v1.0.0", Dir: fx},
		{Version: "v1.0.1", Dir: fx},
	})
	var out, errb bytes.Buffer
	code := run([]string{"history", "-proxy", srv.URL, "-sumdb", "off", "-depsdev", "off", "-cache", t.TempDir(),
		"example.com/broken"}, &out, &errb)
	if code != 3 {
		t.Fatalf("exit %d, want 3; stderr %s", code, errb.String())
	}
	for _, want := range []string{
		"example.com/broken: 2 releases, 1 pair\n",
		"    |  patch  UNKNOWN\n    |    error: v1.0.0: broken.go:6:28: undefined: undefinedName\n",
		"1 pair: 0 compatible, 0 breaking, 1 unknown; 0 semver violations",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestUsageCommand(t *testing.T) {
	app := filepath.Join("..", "..", "testdata", "fixtures", "usage", "app")
	code, out, errOut := runProcess(t, "usage", app)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	// the method value line and the total, see testdata/fixtures/usage/README.md
	for _, want := range []string{
		"main.go:19:13        example.com/kit@v1.0.0  kit.Server.Start  method  method value\n",
		"21 references to 15 symbols of 1 module\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}

	code, out, _ = runProcess(t, "usage", "-json", "-tests", app)
	if code != 0 {
		t.Fatalf("json exit %d", code)
	}
	var res struct {
		Module string `json:"module"`
		Refs   []struct {
			File   string `json:"file"`
			Symbol string `json:"symbol"`
		} `json:"refs"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	if res.Module != "example.com/app" || len(res.Refs) != 23 { // 21 plus 2 in main_test.go
		t.Errorf("module %s, %d refs", res.Module, len(res.Refs))
	}
}

func TestUsageCommandErrors(t *testing.T) {
	broken := filepath.Join("..", "..", "testdata", "fixtures", "broken")
	if code, out, _ := runProcess(t, "usage", broken); code != 3 || !strings.Contains(out, "undefined: undefinedName") {
		t.Errorf("broken module: exit %d\n%s", code, out)
	}
	if code, _, _ := runProcess(t, "usage", t.TempDir()); code != 2 {
		t.Errorf("dir without go.mod: exit %d, want 2", code)
	}
	if code, _, _ := runProcess(t, "usage", "a", "b"); code != 2 {
		t.Errorf("two dirs: exit %d, want 2", code)
	}
}

// meterFlags serves the impact fixture releases, v1.0.1 is a copy of v1.0.0 so that upgrade is safe
func meterFlags(t *testing.T) []string {
	t.Setenv("GONOSUMDB", "")
	t.Setenv("GOPRIVATE", "")
	fx := filepath.Join("..", "..", "testdata", "fixtures", "impact", "meter")
	srv := testproxy.New(t, "example.com/meter", []testproxy.Release{
		{Version: "v1.0.0", Dir: filepath.Join(fx, "v1.0.0"), Time: time.Now()},
		{Version: "v1.0.1", Dir: filepath.Join(fx, "v1.0.0"), Time: time.Now()},
		{Version: "v1.1.0", Dir: filepath.Join(fx, "v1.1.0"), Time: time.Now()},
	})
	db := testproxy.NewSumDB(t, "sum.test", srv.GoSum)
	return []string{"-proxy", srv.URL, "-sumdb", db.GOSUMDB(), "-cache", t.TempDir()}
}

var impactApp = filepath.Join("..", "..", "testdata", "fixtures", "impact", "app")

func TestImpactCommandText(t *testing.T) {
	args := append(append([]string{"impact"}, meterFlags(t)...), "example.com/meter@v1.1.0", impactApp)
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	if code != 1 {
		t.Fatalf("exit %d, want 1\n%s%s", code, out.String(), errb.String())
	}
	// the four lines go build fails at, see testdata/fixtures/impact/README.md
	for _, want := range []string{
		"example.com/meter v1.0.0 -> v1.1.0 (minor step) in example.com/app\n",
		"main.go:15:18  meter.Parse",
		"main.go:20:14  meter.Reading.Scale",
		"main.go:23:16  meter.Base.Label",
		"main.go:24:16  meter.Source.Close",
		"4 places in your code hit 4 of 5 incompatible changes (12 references to the module)\n",
		"not used here: meter.Max\n",
	} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
	if strings.Contains(out.String(), "meter.Format") || strings.Contains(out.String(), "main.go:19:") {
		t.Errorf("unchanged Format reported:\n%s", out.String())
	}
}

func TestImpactCommandJSON(t *testing.T) {
	args := append(append([]string{"impact", "-json"}, meterFlags(t)...), "example.com/meter@v1.1.0", impactApp)
	var out, errb bytes.Buffer
	if code := run(args, &out, &errb); code != 1 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var r struct {
		From, To, Replace string
		Hits              []struct {
			File   string `json:"file"`
			Line   int    `json:"line"`
			Symbol string `json:"symbol"`
			Match  string `json:"match"`
			Change struct {
				Symbol string `json:"symbol"`
			} `json:"change"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range r.Hits {
		got = append(got, fmt.Sprintf("%s:%d %s->%s %s", h.File, h.Line, h.Symbol, h.Change.Symbol, h.Match))
	}
	want := "main.go:15 Parse->Parse symbol|main.go:20 Reading.Scale->Reading.Scale symbol|main.go:23 Base.Label->Base.Label symbol|main.go:24 Source->Source.Close interface"
	if strings.Join(got, "|") != want || r.From != "v1.0.0" || r.To != "v1.1.0" || r.Replace != "../meter/v1.0.0" {
		t.Errorf("got %s from %s to %s replace %s", strings.Join(got, "|"), r.From, r.To, r.Replace)
	}
}

func TestImpactCommandSafeUpgradeExits0(t *testing.T) {
	args := append(append([]string{"impact"}, meterFlags(t)...), "example.com/meter@v1.0.1", impactApp)
	var out, errb bytes.Buffer
	if code := run(args, &out, &errb); code != 0 {
		t.Fatalf("exit %d, want 0\n%s%s", code, out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "0 places in your code hit 0 of 0 incompatible changes") || !strings.Contains(out.String(), "OK: ") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestImpactCommandErrors(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"impact"}, "Usage:"},
		{[]string{"impact", "example.com/meter", impactApp}, "want <module>@<version>"},
		{[]string{"impact", "example.com/meter@1.1", impactApp}, "want <module>@<version>"},
		{[]string{"impact", "example.com/nope@v1.0.0", impactApp}, "does not require example.com/nope"},
		{[]string{"impact", "example.com/meter@v1.0.0", impactApp}, "already requires example.com/meter v1.0.0"},
		{[]string{"impact", "example.com/meter@v0.9.0", impactApp}, "older than the required v1.0.0"},
		{[]string{"impact", "example.com/meter@v1.1.0", t.TempDir()}, "go.mod"},
	} {
		var out, errb bytes.Buffer
		if code := run(c.args, &out, &errb); code != 2 || !strings.Contains(errb.String(), c.want) {
			t.Errorf("%v: exit %d stderr %q, want 2 and %q", c.args, code, errb.String(), c.want)
		}
	}
}
