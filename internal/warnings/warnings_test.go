package warnings

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/impact"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/surface"
	"github.com/SameerIndrayan/semver-drift/internal/usage"
)

func TestBumps(t *testing.T) {
	older := []byte(`module example.com/c

go 1.21

require (
	example.com/a v1.2.0
	example.com/b v0.3.0 // indirect
	example.com/same v1.0.0
	example.com/down v1.0.0
	example.com/ind v1.0.0
	example.com/pseudo v0.0.0-20240101000000-abcdefabcdef
	example.com/inc v2.0.0+incompatible
	example.com/pre v1.0.0
)
`)
	newer := []byte(`module example.com/c

go 1.22

require (
	example.com/a v1.3.0
	example.com/b v0.4.0
	example.com/same v1.0.0
	example.com/down v0.9.0
	example.com/ind v1.1.0 // indirect
	example.com/pseudo v1.0.0
	example.com/inc v2.1.0+incompatible
	example.com/pre v1.1.0-rc.1
	example.com/fresh v1.0.0
)
`)
	got, err := Bumps(older, newer)
	if err != nil {
		t.Fatal(err)
	}
	want := []Bump{
		{"example.com/a", "v1.2.0", "v1.3.0"}, // plain minor bump
		{"example.com/b", "v0.3.0", "v0.4.0"}, // indirect before, direct now, still a version the consumer moved
	} // same, downgrade, indirect, pseudo, +incompatible, pre-release and new requirement all left out
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestGoOK(t *testing.T) {
	for _, tc := range []struct {
		mod  string
		want bool
	}{
		{"module m\n", true}, // no directive, an old module
		{"module m\ngo 1.21\n", true},
		{"module m\ngo 1.23\n", true},
		{"module m\ngo 1.23.4\n", true}, // equal is fine
		{"module m\ngo 1.23.5\n", false},
		{"module m\ngo 1.24.0\n", false},
		{"module m\ngo 1.21rc1\n", false}, // not a plain version, treated as too new
	} {
		if got := GoOK([]byte(tc.mod), "1.23.4"); got != tc.want {
			t.Errorf("GoOK(%q) = %v, want %v", tc.mod, got, tc.want)
		}
	}
}

type fakeMods map[string]string // module@version -> go.mod

func (f fakeMods) GoMod(_ context.Context, path, version string) ([]byte, error) {
	s, ok := f[path+"@"+version]
	if !ok {
		return nil, errors.New("not found")
	}
	return []byte(s), nil
}

func rels(vs ...string) []sample.Release {
	var out []sample.Release
	for _, v := range vs {
		out = append(out, sample.Release{Version: v})
	}
	return out
}

func TestCases(t *testing.T) {
	src := fakeMods{
		"example.com/c@v1.0.0": "module example.com/c\ngo 1.21\nrequire example.com/x v0.9.0\n",
		"example.com/c@v1.1.0": "module example.com/c\ngo 1.21\nrequire example.com/x v1.0.0\n",
		"example.com/c@v1.2.0": "module example.com/c\ngo 1.24.0\nrequire example.com/x v1.1.0\n",
		"example.com/c@v1.3.0": "module example.com/c\ngo 1.24.0\nrequire example.com/x v1.2.0\n",
		"example.com/x@v1.0.0": "module example.com/x\ngo 1.20\n",
		"example.com/x@v1.1.0": "module example.com/x\ngo 1.25.0\n",
		"example.com/x@v1.2.0": "module example.com/x\ngo 1.25.0\n",
		"example.com/y@v0.1.0": "module example.com/y\nrequire example.com/z v0.1.0\n",
		"example.com/y@v0.2.0": "module example.com/y\nrequire example.com/z v0.2.0\n",
		"example.com/y@v0.3.0": "module example.com/y\nrequire example.com/z v0.3.0\n",
		"example.com/y@v0.4.0": "module example.com/y\nrequire example.com/z v0.4.0\n",
		"example.com/z@v0.2.0": "module example.com/z\n",
		"example.com/z@v0.3.0": "module example.com/z\n",
		"example.com/z@v0.4.0": "module example.com/z\n",
	}
	mods := []sample.Module{
		{Module: "example.com/c", Releases: rels("v1.0.0", "v1.1.0", "v1.2.0", "v1.3.0")},
		{Module: "example.com/y", Releases: rels("v0.1.0", "v0.2.0", "v0.3.0", "v0.4.0")},
		{Module: "example.com/gone", Releases: rels("v1.0.0", "v1.0.1")},
	}
	cases, skips := Cases(context.Background(), src, mods, 2, "1.23.4")
	var got []string
	for _, c := range cases {
		got = append(got, c.ID()+" from "+c.From+" in "+c.Next)
	}
	want := []string{
		// c v1.2.0..v1.3.0 needs go 1.24, c v1.1.0..v1.2.0 moves x to a release that needs go 1.25, so only the oldest step is left
		"example.com/c@v1.0.0+example.com/x@v1.0.0 from v0.9.0 in v1.1.0",
		// y has three good steps, the limit keeps the newest two
		"example.com/y@v0.3.0+example.com/z@v0.4.0 from v0.3.0 in v0.4.0",
		"example.com/y@v0.2.0+example.com/z@v0.3.0 from v0.2.0 in v0.3.0",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("cases\ngot:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var sk []string
	for _, s := range skips {
		sk = append(sk, s.Consumer+" "+s.Version+".."+s.Next+" "+s.Reason)
	}
	wantSkips := []string{
		"example.com/c v1.2.0..v1.3.0 needs newer go",
		"example.com/gone v1.0.0..v1.0.1 go.mod: not found",
	}
	if strings.Join(sk, "\n") != strings.Join(wantSkips, "\n") {
		t.Errorf("skips\ngot:\n%s\nwant:\n%s", strings.Join(sk, "\n"), strings.Join(wantSkips, "\n"))
	}
}

func TestParseBuild(t *testing.T) {
	root := filepath.FromSlash("/w/app")
	modcache := filepath.FromSlash("/m")
	out := strings.Join([]string{
		"go: downloading example.com/dep v1.1.0",
		"# example.com/app",
		"./main.go:15:24: not enough arguments in call to meter.Parse",
		"\thave (string)",
		"\twant (string, bool)",
		"./main.go:20:14: r.Scale undefined (type meter.Reading has no field or method Scale)",
		"# example.com/app/sub",
		"sub/x.go:3:2: undefined: dep.Gone",
		"sub/x.go:9:2: too many errors",
		filepath.FromSlash("/w/app/z.go") + ":1: syntax error", // no column
		filepath.FromSlash("/m/example.com/other@v1.0.0/o.go") + ":7:10: undefined: dep.Gone",
		"../../m/example.com/third@v1.2.0/t.go:4:1: undefined: dep.Gone", // go uses ../ when that is shorter than the full path
		filepath.FromSlash("/elsewhere/x.go") + ":2:3: odd",
		"",
	}, "\n")
	errs, other := ParseBuild(out, root, modcache)
	want := []BuildError{
		{File: "main.go", Line: 15, Col: 24, Msg: "not enough arguments in call to meter.Parse"},
		{File: "main.go", Line: 20, Col: 14, Msg: "r.Scale undefined (type meter.Reading has no field or method Scale)"},
		{File: "sub/x.go", Line: 3, Col: 2, Msg: "undefined: dep.Gone"},
		{File: "z.go", Line: 1, Msg: "syntax error"},                                                         // a full path inside the root is made relative
		{File: "example.com/other@v1.0.0/o.go", Line: 7, Col: 10, Msg: "undefined: dep.Gone", Outside: true}, // relative to the module cache
		{File: "example.com/third@v1.2.0/t.go", Line: 4, Col: 1, Msg: "undefined: dep.Gone", Outside: true},
		{File: "/elsewhere/x.go", Line: 2, Col: 3, Msg: "odd", Outside: true}, // neither, full path kept
	}
	if !reflect.DeepEqual(errs, want) {
		t.Errorf("errors\ngot  %+v\nwant %+v", errs, want)
	}
	if !reflect.DeepEqual(other, []string{"go: downloading example.com/dep v1.1.0"}) {
		t.Errorf("other = %q", other)
	}
}

func TestGoProblems(t *testing.T) {
	other := []string{
		"go: downloading example.com/dep v1.1.0",
		"go: finding module for package example.com/dep/x",
		"go: upgraded example.com/dep v1.0.0 => v1.1.0",
		"runtime.main_main·f: function main is undeclared in the main package", // link error, no position
		"go: example.com/dep@v1.1.0 requires go >= 1.24 (running go 1.23.4; GOTOOLCHAIN=local)",
	}
	got := GoProblems(other)
	want := []string{"go: example.com/dep@v1.1.0 requires go >= 1.24 (running go 1.23.4; GOTOOLCHAIN=local)"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

func hit(file string, line int, sym string) impact.Hit {
	var h impact.Hit
	h.File, h.Line = file, line
	h.Change = drift.Change{Symbol: sym}
	return h
}

func TestScore(t *testing.T) {
	rep := &impact.Report{
		Refs: 7, Breaking: 3,
		Hits: []impact.Hit{
			hit("main.go", 15, "Parse"),
			hit("main.go", 15, "Options"), // second change on the same line, one hit line
			hit("x.go", 4, "Gone"),
		},
		Unused: []drift.Change{{Symbol: "Max"}},
	}
	errs := []BuildError{
		{File: "main.go", Line: 15, Col: 24, Msg: "not enough arguments"},
		{File: "main.go", Line: 15, Col: 30, Msg: "cannot use opts"}, // same line again
		{File: "sub/y.go", Line: 3, Col: 2, Msg: "undefined: dep.Other"},
		{File: "/m/o.go", Line: 7, Outside: true, Msg: "undefined: dep.Gone"},
	}
	r := Score(rep, errs)
	if r.Refs != 7 || r.Raw != 3 || r.Matched != 2 || r.HitLines != 2 {
		t.Errorf("refs %d raw %d matched %d hit lines %d, want 7 3 2 2", r.Refs, r.Raw, r.Matched, r.HitLines)
	}
	if r.ErrLines != 2 || r.Predicted != 1 || r.Outside != 1 {
		t.Errorf("error lines %d predicted %d outside %d, want 2 1 1", r.ErrLines, r.Predicted, r.Outside)
	}
	if len(r.Missed) != 1 || r.Missed[0].File != "sub/y.go" || r.Missed[0].Line != 3 {
		t.Errorf("missed = %+v, want sub/y.go:3", r.Missed)
	}
	if want := []string{"main.go:15 Parse", "x.go:4 Gone"}; !reflect.DeepEqual(r.Hits, want) {
		t.Errorf("hits = %q, want %q", r.Hits, want)
	}
	if !r.Broke() || !r.Flagged() {
		t.Error("want broke and flagged")
	}
}

func TestTally(t *testing.T) {
	rs := []Result{
		{Case: Case{Consumer: "a"}, Status: StatusMeasured, Raw: 4, Matched: 1, HitLines: 2, ErrLines: 2, Predicted: 2}, // caught
		{Case: Case{Consumer: "a"}, Status: StatusMeasured, Raw: 0, ErrLines: 1, Missed: []BuildError{{File: "m.go"}}},  // missed, raw diff silent too
		{Case: Case{Consumer: "b"}, Status: StatusMeasured, Raw: 5, Matched: 1, HitLines: 1},                            // flagged, still compiles
		{Case: Case{Consumer: "b"}, Status: StatusMeasured, Raw: 1, Outside: 3},                                         // broke only in another module
		{Case: Case{Consumer: "c"}, Status: StatusBaseline, Raw: 9, Matched: 9, HitLines: 9, ErrLines: 9},               // not counted
	}
	s := Tally(rs)
	want := Summary{
		Cases: 5, Consumers: 2, Measured: 4,
		ByStatus:   map[string]int{StatusMeasured: 4, StatusBaseline: 1},
		Reasons:    map[string]int{"baseline-fails: no note": 1},
		RawChanges: 10, MatchedChanges: 2, Reduction: 0.8, // 1 - 2/10
		RawWarned: 3, MatchWarned: 2,
		Broke: 2, BrokeCaught: 1, BrokeMissed: 1, BrokeRaw: 1, OnlyOutside: 1,
		ErrLines: 3, PredictedLines: 2, MissedLines: 1, FlaggedNoBreak: 1,
		Failed: 3, FailedMissed: 2, // the missed one and the one that broke only in another module
	}
	if fmt.Sprintf("%.6f", s.Reduction) != "0.800000" {
		t.Errorf("reduction %v", s.Reduction)
	}
	s.Reduction, want.Reduction = 0, 0
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got  %+v\nwant %+v", s, want)
	}
}

// the impact fixture end to end: the real go build after the upgrade fails at the four lines impact reports
func TestFixtureAgainstCompiler(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	fx := filepath.Join("..", "..", "testdata", "fixtures", "impact")
	res, err := usage.Load(filepath.Join(fx, "app"), usage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	load := func(v string) *surface.Surface {
		s, err := surface.Load(filepath.Join(fx, "meter", v), "example.com/meter", v)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	rep := impact.Build(res, drift.Compare(load("v1.0.0"), load("v1.1.0")))

	tmp := t.TempDir()
	for _, f := range []string{"app/main.go", "meter/v1.1.0/go.mod", "meter/v1.1.0/meter.go"} {
		b, err := os.ReadFile(filepath.Join(fx, filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(tmp, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gomod := "module example.com/app\n\ngo 1.21\n\nrequire example.com/meter v1.1.0\n\nreplace example.com/meter => ../meter/v1.1.0\n"
	if err := os.WriteFile(filepath.Join(tmp, "app", "go.mod"), []byte(gomod), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "build", "-gcflags=-e", "./...")
	cmd.Dir = filepath.Join(tmp, "app")
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("build after the upgrade passed, want four errors:\n%s", out)
	}
	errs, _ := ParseBuild(string(out), cmd.Dir, "")
	r := Score(rep, errs)
	if r.Raw != 5 || r.Matched != 4 || r.HitLines != 4 {
		t.Errorf("raw %d matched %d hit lines %d, want 5 4 4", r.Raw, r.Matched, r.HitLines) // max is the unused one
	}
	if r.ErrLines != 4 || r.Predicted != 4 || len(r.Missed) != 0 || r.Outside != 0 {
		t.Errorf("error lines %d predicted %d missed %+v outside %d, want 4 4 none 0\n%s", r.ErrLines, r.Predicted, r.Missed, r.Outside, out)
	}
}

func TestReason(t *testing.T) {
	for note, want := range map[string]string{
		"go list -m all: go: go.opentelemetry.io/otel@v1.37.0 (replaced by ../): reading ../go.mod":                   "go.mod replaces a module with a directory outside the zip",
		"go build: package x/nsenter: build constraints exclude all Go files in /w":                                   "a package builds only with cgo or on another platform",
		"go: example.com/d@v1.1.0 requires go >= 1.24 (running go 1.23.4)":                                            "needs newer go",
		"v1.36.0: no importable packages / v1.37.0: no importable packages":                                           "no importable packages",
		"v0.2.1: /s/x.go:3:1: undefined: unix.Foo":                                                                    "a release does not type-check",
		"v1.36.0: /s/config.go:6:8: could not import go.opentelemetry.io/otel/attribute (invalid package name: \"\")": "a release does not type-check",
		"something new": "other",
	} {
		if got := Reason(note); got != want {
			t.Errorf("Reason(%q) = %q, want %q", note, got, want)
		}
	}
}

func TestMarkdown(t *testing.T) {
	rs := []Result{
		{Case: Case{Consumer: "ex.com/c", Version: "v1.0.0", Bump: Bump{Module: "ex.com/d", To: "v1.1.0"}}, Selected: "v1.0.0", Step: "minor",
			Status: StatusMeasured, Raw: 4, Matched: 1, HitLines: 1, ErrLines: 2, Predicted: 1, Outside: 1,
			Missed: []BuildError{{File: "a.go", Line: 9, Col: 2, Msg: "undefined: d.X"}},
			Errors: []BuildError{{File: "ex.com/e@v1.0.0/e.go", Line: 3, Col: 1, Msg: "bad | pipe", Outside: true}}},
		{Case: Case{Consumer: "ex.com/c", Version: "v1.0.0", Bump: Bump{Module: "ex.com/q", To: "v0.2.0"}}, Status: StatusMeasured}, // nothing to say, no row
		{Case: Case{Consumer: "ex.com/z", Version: "v0.1.0"}, Status: StatusBaseline},
	}
	o := &Output{Steps: 2, Go: "1.23.4", Summary: Tally(rs), Results: rs}
	var b strings.Builder
	if err := Markdown(&b, o); err != nil {
		t.Fatal(err)
	}
	md := b.String()
	for _, want := range []string{
		"Upgrades: 3 from 2 consumer release steps (newest 2 per consumer, go 1.23.4); measured 2 in 1 consumers.",
		"Not measured: baseline-fails 1.\n- baseline-fails: no note: 1\n",
		"| upgrades whose build failed anywhere | 1 |",
		"| incompatible changes reported | 4 | 1 |",
		"| upgrades with a warning | 1 | 1 |",
		"Reduction in reported changes: 75.0% (1 - 1/4).",
		"| of those, missed by usage matching | 0 |", // the broken upgrade was flagged
		"| ex.com/c v1.0.0 | ex.com/d v1.0.0..v1.1.0 | minor | 4 | 1 | 1 | 2 | 1 | 1 |",
		"- ex.com/c v1.0.0, ex.com/d..v1.1.0: `a.go:9:2` undefined: d.X",
		"`ex.com/e@v1.0.0/e.go:3:1` bad \\| pipe", // pipes escaped for the table renderer
	} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in\n%s", want, md)
		}
	}
	if strings.Contains(md, "ex.com/q") {
		t.Error("quiet upgrade got a row")
	}
}
