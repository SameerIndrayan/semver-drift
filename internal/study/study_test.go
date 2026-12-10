package study

import (
	"context"
	"errors"
	"math"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

// verdicts maps "module old" to the status the fake differ returns.
type fakeDiffer struct {
	verdicts map[string]drift.Status
	mu       sync.Mutex
	running  int
	peak     int
}

func (f *fakeDiffer) Diff(ctx context.Context, module, old, new string) (*drift.Report, analyze.Timing, error) {
	f.mu.Lock()
	f.running++
	f.peak = max(f.peak, f.running)
	f.mu.Unlock()
	time.Sleep(2 * time.Millisecond)
	f.mu.Lock()
	f.running--
	f.mu.Unlock()
	if old == "bad" {
		return nil, analyze.Timing{}, errors.New("versions must be semantic versions")
	}
	st, ok := f.verdicts[module+" "+old]
	if !ok {
		st = drift.StatusCompatible
	}
	r := &drift.Report{Module: module, Old: old, New: new, Status: st,
		Changes: []drift.Change{{Symbol: "Added", Kind: drift.KindAdded}}}
	switch st {
	case drift.StatusBreaking:
		r.Changes = append(r.Changes,
			drift.Change{Symbol: "Gone", Kind: drift.KindRemoved, Breaking: true},
			drift.Change{Symbol: "F", Kind: drift.KindSignatureChanged, Breaking: true})
	case drift.StatusUnknown:
		r.Changes = nil
		r.Errors = []string{"load " + module + "@" + new + ": x.go:3:2: undefined: y"}
	}
	return r, analyze.Timing{}, nil
}

func mod(path string, vs ...string) sample.Module {
	m := sample.Module{Module: path}
	for _, v := range vs {
		m.Releases = append(m.Releases, sample.Release{Version: v})
	}
	m.Pairs = versions.Pairs(path, vs)
	return m
}

// The sample of the hand-worked example in docs/HOW_IT_WORKS.md, section 8.
//
//	example.com/a  v0.1.0 v0.2.0 v1.0.0 v1.0.1 v1.1.0 v1.2.0
//	  v0.1.0..v0.2.0 v0 breaking, v0.2.0..v1.0.0 v0 compatible,
//	  v1.0.0..v1.0.1 patch compatible, v1.0.1..v1.1.0 minor breaking,
//	  v1.1.0..v1.2.0 minor unknown
//	example.com/b  v1.0.0 v1.0.1 v1.0.2 v1.1.0
//	  patch compatible, patch breaking, minor compatible
//	example.com/c  one release; example.com/d  release list error;
//	example.com/e  no release
func handSample() ([]sample.Module, *fakeDiffer) {
	ms := []sample.Module{
		mod("example.com/a", "v0.1.0", "v0.2.0", "v1.0.0", "v1.0.1", "v1.1.0", "v1.2.0"),
		mod("example.com/b", "v1.0.0", "v1.0.1", "v1.0.2", "v1.1.0"),
		mod("example.com/c", "v1.0.0"),
		{Module: "example.com/d", Error: "list: 410 Gone"},
		{Module: "example.com/e"},
	}
	f := &fakeDiffer{verdicts: map[string]drift.Status{
		"example.com/a v0.1.0": drift.StatusBreaking,
		"example.com/a v1.0.1": drift.StatusBreaking,
		"example.com/a v1.1.0": drift.StatusUnknown,
		"example.com/b v1.0.1": drift.StatusBreaking,
	}}
	return ms, f
}

func TestRunHandWorkedSample(t *testing.T) {
	ms, f := handSample()
	var forgotten []string
	var progress []int
	res, err := Run(context.Background(), f, ms, Options{
		Jobs:     3,
		Forget:   func(m, v string) { forgotten = append(forgotten, m+"@"+v) },
		Progress: func(done, total int, _ string, _ Pair) { progress = append(progress, done*100+total) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if f.peak > 3 {
		t.Errorf("peak concurrency %d with Jobs 3", f.peak)
	}
	if len(progress) != 8 || progress[7] != 808 {
		t.Errorf("progress = %v", progress)
	}
	// Every release of a and b is freed exactly once, after its last pair.
	sort.Strings(forgotten)
	want := []string{
		"example.com/a@v0.1.0", "example.com/a@v0.2.0", "example.com/a@v1.0.0", "example.com/a@v1.0.1", "example.com/a@v1.1.0", "example.com/a@v1.2.0",
		"example.com/b@v1.0.0", "example.com/b@v1.0.1", "example.com/b@v1.0.2", "example.com/b@v1.1.0",
	}
	if !reflect.DeepEqual(forgotten, want) {
		t.Errorf("forgotten = %v", forgotten)
	}

	wantSkipped := []Skipped{
		{Module: "example.com/c", Why: "one tagged release, no pair"},
		{Module: "example.com/d", Why: "release list: list: 410 Gone"},
		{Module: "example.com/e", Why: "no tagged release"},
	}
	if !reflect.DeepEqual(res.Skipped, wantSkipped) {
		t.Errorf("skipped = %+v", res.Skipped)
	}
	if len(res.Modules) != 2 || res.Modules[0].Releases != 6 || len(res.Modules[0].Pairs) != 5 {
		t.Fatalf("modules = %+v", res.Modules)
	}
	// Pairs stay in release order; only incompatible changes are kept.
	minor := res.Modules[0].Pairs[3]
	if minor.Old != "v1.0.1" || minor.Step != versions.StepMinor || minor.Status != drift.StatusBreaking ||
		minor.Incompatible != 2 || minor.Compatible != 1 || len(minor.Changes) != 2 || minor.Changes[0].Symbol != "Gone" {
		t.Errorf("a minor pair = %+v", minor)
	}
	unk := res.Modules[0].Pairs[4]
	if unk.Status != drift.StatusUnknown || unk.Reason != "type-check" || len(unk.Errors) != 1 {
		t.Errorf("a unknown pair = %+v", unk)
	}
	if !reflect.DeepEqual(res.UnknownReasons, map[string]int{"type-check": 1}) {
		t.Errorf("unknown reasons = %v", res.UnknownReasons)
	}

	// Worked by hand:
	//   patch: a 1 compatible; b 1 compatible + 1 breaking -> 3 pairs,
	//          2 modules, 1 module breaking, share 1/3
	//   minor: a 1 breaking + 1 unknown; b 1 compatible -> 3 pairs,
	//          share 1/2 of the 2 analysed, floor 1/3, ceiling 2/3
	//   patch+minor: 6 pairs, 3 compatible, 2 breaking, 1 unknown,
	//          2 modules, both with a breaking pair, share 2/5
	//   v0: a 1 breaking + 1 compatible, share 1/2
	got := res.Rows
	check := func(i int, label string, mods, modsB, pairs, comp, brk, unk int, share, floor, ceil float64) {
		t.Helper()
		r := got[i]
		if r.Label != label || r.Modules != mods || r.ModulesBreaking != modsB || r.Pairs != pairs ||
			r.Compatible != comp || r.Breaking != brk || r.Unknown != unk {
			t.Errorf("row %d = %+v", i, r)
		}
		for _, x := range [][2]float64{{r.Share, share}, {r.Floor, floor}, {r.Ceiling, ceil}} {
			if math.Abs(x[0]-x[1]) > 1e-12 {
				t.Errorf("row %s: share/floor/ceiling %v %v %v, want %v %v %v", label, r.Share, r.Floor, r.Ceiling, share, floor, ceil)
				break
			}
		}
	}
	if len(got) != 4 {
		t.Fatalf("%d rows", len(got))
	}
	check(0, "patch", 2, 1, 3, 2, 1, 0, 1.0/3, 1.0/3, 1.0/3)
	check(1, "minor", 2, 1, 3, 1, 1, 1, 1.0/2, 1.0/3, 2.0/3)
	check(2, "patch+minor", 2, 2, 6, 3, 2, 1, 2.0/5, 2.0/6, 3.0/6)
	check(3, "v0", 1, 1, 2, 1, 1, 0, 1.0/2, 1.0/2, 1.0/2)
}

func TestRunDifferErrorIsUnknown(t *testing.T) {
	m := sample.Module{Module: "example.com/m", Releases: []sample.Release{{Version: "v1.0.0"}, {Version: "v1.0.1"}},
		Pairs: []versions.Pair{{Old: "bad", New: "v1.0.1", Step: versions.StepPatch}}}
	res, err := Run(context.Background(), &fakeDiffer{}, []sample.Module{m}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	p := res.Modules[0].Pairs[0]
	if p.Status != drift.StatusUnknown || p.Reason != "other" || p.Errors[0] != "versions must be semantic versions" {
		t.Errorf("pair = %+v", p)
	}
	if res.Rows[0].Unknown != 1 || res.Rows[0].Share != 0 || res.Rows[0].CIHigh != 0 {
		t.Errorf("patch row = %+v", res.Rows[0])
	}
}

func TestRunSkipsOtherSteps(t *testing.T) {
	m := mod("example.com/m", "v1.0.0", "v1.0.1")
	m.Pairs = append(m.Pairs, versions.Pair{Old: "v1.0.1", New: "v1.1.0-rc.1", Step: versions.StepPrerelease})
	res, err := Run(context.Background(), &fakeDiffer{}, []sample.Module{m}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Modules[0].Pairs) != 1 || !reflect.DeepEqual(res.Skipped,
		[]Skipped{{Module: "example.com/m", Pair: "v1.0.1..v1.1.0-rc.1", Why: "step prerelease"}}) {
		t.Errorf("pairs %+v skipped %+v", res.Modules[0].Pairs, res.Skipped)
	}
}

func TestRunStopsWithContext(t *testing.T) {
	ms, f := handSample()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, f, ms, Options{}); err == nil || !strings.Contains(err.Error(), "of 8 pairs") {
		t.Errorf("err = %v", err)
	}
}

// Worked by hand with z = 1.96: for 5 of 10, p = 0.5, z^2/n = 0.38416,
// centre = (0.5 + 0.19208) / 1.38416 = 0.5, half-width =
// 1.96 / 1.38416 * sqrt(0.025 + 0.009604) = 1.41602 * 0.186021 = 0.26341.
// For 0 of 10: centre = 0.19208 / 1.38416 = 0.138771 = half-width, so the
// interval is [0, 0.27754].
func TestWilson(t *testing.T) {
	for _, c := range []struct {
		k, n   int
		lo, hi float64
	}{
		{5, 10, 0.23659, 0.76341},
		{0, 10, 0, 0.27754},
		{10, 10, 0.72246, 1},
		{0, 0, 0, 0},
		{5, 11, 0.21271, 0.71991}, // eval upgrade precision, centre 0.466313 half 0.253600 worked in how it works section 17
		{5, 5, 0.56552, 1},        // eval upgrade recall, centre 0.782754 half 0.217246 so hi lands on 1
		{1, 80, 0.00221, 0.06746}, // eval line precision, centre 0.034837 half 0.032627
	} {
		lo, hi := Wilson(c.k, c.n)
		if math.Abs(lo-c.lo) > 5e-5 || math.Abs(hi-c.hi) > 5e-5 {
			t.Errorf("Wilson(%d, %d) = %.5f, %.5f; want %.5f, %.5f", c.k, c.n, lo, hi, c.lo, c.hi)
		}
	}
}

func TestMarkdownHandWorkedSample(t *testing.T) {
	ms, f := handSample()
	res, err := Run(context.Background(), f, ms, Options{Jobs: 2})
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := Markdown(&b, res); err != nil {
		t.Fatal(err)
	}
	// Intervals: Wilson(1,3) = 6.1%-79.2%, Wilson(1,2) = 9.5%-90.5%,
	// Wilson(2,5) = 11.8%-76.9%.
	want := `| pairs | modules | pairs analysed | compatible | breaking | unknown | breaking share (95% CI) | if unknowns were compatible / breaking | modules with a breaking pair |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| v1+ patch | 2 | 3 | 2 | 1 | 0 | 33.3% (6.1%-79.2%) | 33.3% / 33.3% | 1 |
| v1+ minor | 2 | 3 | 1 | 1 | 1 | 50.0% (9.5%-90.5%) | 33.3% / 66.7% | 1 |
| v1+ patch and minor | 2 | 6 | 3 | 2 | 1 | 40.0% (11.8%-76.9%) | 33.3% / 50.0% | 2 |
| v0 (no promise) | 1 | 2 | 1 | 1 | 0 | 50.0% (9.5%-90.5%) | 50.0% / 50.0% | 1 |

Unknown pairs: 1 (type-check 1).
Sample: 5 modules; 2 with at least one studied pair; 3 skipped (no tagged release 1, one tagged release, no pair 1, release list error 1); 0 pairs of other steps skipped.

Modules with the most breaking v1+ patch and minor pairs:

| module | patch and minor pairs | breaking | unknown |
|---|---:|---:|---:|
| example.com/a | 3 | 1 | 1 |
| example.com/b | 3 | 1 | 0 |
`
	if b.String() != want {
		t.Errorf("markdown:\n%s\nwant:\n%s", b.String(), want)
	}
}

// The first five messages are copied from real unknown pairs of the
// study (the cache directory shortened to /c).
func TestReason(t *testing.T) {
	for _, c := range []struct {
		errs []string
		want string
	}{
		{[]string{`v0.8.20: load github.com/Microsoft/hcsshim@v0.8.20: err: exit status 1: stderr: go: github.com/Microsoft/go-winio@v0.4.17: Get "https://proxy.golang.org/github.com/%21microsoft/go-winio/@v/v0.4.17.mod": dial tcp 142.251.214.113:443: connect: operation timed out`}, "network"},
		{[]string{`v0.6.3: load github.com/Microsoft/go-winio@v0.6.3: err: exit status 1: stderr: go: errors parsing go.mod:
go.mod:16: unknown directive: tool`}, "needs newer go"},
		{[]string{
			`v0.3.4: /c/src/github.com/Microsoft/go-winio@v0.3.4/privilege.go:12:2: could not import golang.org/x/sys/windows (invalid package name: "")`,
			`v0.3.4: /c/src/github.com/Microsoft/go-winio@v0.3.4/file.go:45:13: undefined: syscall.Overlapped`,
		}, "other platform"},
		{[]string{`v0.7.12: /c/src/github.com/Microsoft/hcsshim@v0.7.12/hcn/hcn.go:66:25: undefined: syscall.Handle`}, "other platform"},
		{[]string{`checksum mismatch for example.com/m@v1.0.0: downloaded zip has h1:a, sum.golang.org records h1:b; the proxy served different code than was published`}, "checksum"},
		{[]string{`v1.2.0: zip example.com/m@v1.2.0: GET https://proxy.golang.org/example.com/m/@v/v1.2.0.zip: not found (HTTP 404)`}, "download"},
		{[]string{`v1.0.0: no importable packages`}, "no packages"},
		{[]string{`apidiff failed: runtime error: invalid memory address`}, "apidiff"},
		// The file position is not read as the go command's "go: " prefix,
		// and words in the cache path do not count.
		{[]string{`v1.0.0: /c/zip/reading/x.go:3:2: undefined: y`}, "type-check"},
		{[]string{`something new`}, "other"},
	} {
		if got := Reason(c.errs); got != c.want {
			t.Errorf("Reason(%q) = %q, want %q", c.errs, got, c.want)
		}
	}
}

// flaky fails a pair with a network error the first fails times it is
// asked, then answers compatible.
type flaky struct {
	mu    sync.Mutex
	fails map[string]int
	calls map[string]int
}

func (f *flaky) Diff(ctx context.Context, module, old, new string) (*drift.Report, analyze.Timing, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[old]++
	r := &drift.Report{Module: module, Old: old, New: new, Status: drift.StatusCompatible}
	if f.calls[old] <= f.fails[old] {
		r.Status = drift.StatusUnknown
		r.Errors = []string{old + `: load: go: Get "https://proxy.golang.org/x": dial tcp: i/o timeout`}
	}
	return r, analyze.Timing{}, nil
}

func TestRunRetriesNetworkFailures(t *testing.T) {
	m := mod("example.com/m", "v1.0.0", "v1.0.1", "v1.0.2", "v1.0.3")
	// v1.0.0 recovers on the first retry, v1.0.1 never within 2 retries,
	// v1.0.2 never fails.
	f := &flaky{fails: map[string]int{"v1.0.0": 1, "v1.0.1": 5}, calls: map[string]int{}}
	res, err := Run(context.Background(), f, []sample.Module{m}, Options{Retries: 2})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.calls, map[string]int{"v1.0.0": 2, "v1.0.1": 3, "v1.0.2": 1}) {
		t.Errorf("calls = %v", f.calls)
	}
	// Pass 1 fails 2 pairs, pass 2 retries both, pass 3 retries v1.0.1.
	if res.Retried != 3 {
		t.Errorf("retried = %d", res.Retried)
	}
	if r := res.Rows[0]; r.Compatible != 2 || r.Unknown != 1 || !reflect.DeepEqual(res.UnknownReasons, map[string]int{"network": 1}) {
		t.Errorf("patch row %+v, reasons %v", r, res.UnknownReasons)
	}
}

func TestRunWaitsForNetworkThenRedoesPair(t *testing.T) {
	m := mod("example.com/m", "v1.0.0", "v1.0.1", "v1.0.2")
	f := &flaky{fails: map[string]int{"v1.0.0": 1}, calls: map[string]int{}}
	probes := 0
	res, err := Run(context.Background(), f, []sample.Module{m}, Options{
		Jobs: 1,
		// Down for the first two probes, then up.
		Probe: func(context.Context) error {
			probes++
			if probes <= 2 {
				return errors.New("dial tcp: i/o timeout")
			}
			return nil
		},
		ProbeEvery: time.Millisecond,
		MaxWait:    time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if probes != 3 || res.NetworkWaits != 1 || res.Retried != 0 || f.calls["v1.0.0"] != 2 {
		t.Errorf("probes %d, waits %d, retried %d, calls %v", probes, res.NetworkWaits, res.Retried, f.calls)
	}
	if r := res.Rows[0]; r.Compatible != 2 || r.Unknown != 0 {
		t.Errorf("patch row = %+v", r)
	}

	// A network that never comes back: the pair stays unknown after
	// MaxWait instead of blocking the study.
	f = &flaky{fails: map[string]int{"v1.0.0": 99}, calls: map[string]int{}}
	res, err = Run(context.Background(), f, []sample.Module{m}, Options{
		Probe:      func(context.Context) error { return errors.New("down") },
		ProbeEvery: time.Millisecond,
		MaxWait:    5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows[0].Unknown != 1 || res.UnknownReasons["network"] != 1 {
		t.Errorf("row %+v reasons %v", res.Rows[0], res.UnknownReasons)
	}
}
