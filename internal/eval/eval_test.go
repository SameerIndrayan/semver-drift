package eval

import (
	"math"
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
	"github.com/SameerIndrayan/semver-drift/internal/warnings"
)

func TestReadConsumers(t *testing.T) {
	cs, err := ReadConsumers(strings.NewReader(`[{"module":"ex.com/a","version":"v1.2.0","published":"2024-06-01T00:00:00Z"}]`))
	if err != nil || len(cs) != 1 || cs[0].Version != "v1.2.0" {
		t.Fatalf("got %+v %v", cs, err)
	}
	if _, err := ReadConsumers(strings.NewReader(`[{"module":"ex.com/a","version":"latest"}]`)); err == nil {
		t.Error("a version that is not semver was accepted") // pins must be exact releases
	}
}

func TestCommittedConsumers(t *testing.T) {
	f, err := os.Open(filepath.Join("..", "..", "data", "eval", "consumers.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cs, err := ReadConsumers(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 17 {
		t.Errorf("%d consumers, want the 17 in the readme", len(cs))
	}
	for _, c := range cs {
		if c.Published >= "2024-07-01" {
			t.Errorf("%s@%s published %s, the pin rule is the newest release before 2024-07-01", c.Module, c.Version, c.Published)
		}
	}
}

func TestUpgrades(t *testing.T) {
	gomod := []byte(`module ex.com/app

go 1.21

require (
	ex.com/dep v1.2.0
	ex.com/ind v1.0.0 // indirect
	ex.com/top v1.5.0
	ex.com/other v1.0.0
	ex.com/v2dep/v2 v2.0.0
)
`)
	rel := func(vs ...string) []sample.Release {
		var out []sample.Release
		for _, v := range vs {
			out = append(out, sample.Release{Version: v})
		}
		return out
	}
	mods := []sample.Module{
		{Module: "ex.com/dep", Releases: rel("v1.1.0", "v1.2.0", "v1.2.1", "v1.3.0", "v1.4.0")},
		{Module: "ex.com/ind", Releases: rel("v1.0.0", "v1.1.0")},
		{Module: "ex.com/top", Releases: rel("v1.4.0", "v1.5.0")},
		{Module: "ex.com/v2dep/v2", Releases: rel("v2.0.0", "v2.1.0")},
	}
	got, err := Upgrades(Consumer{Module: "ex.com/app", Version: "v0.1.0"}, gomod, mods, 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []Upgrade{
		{Consumer: "ex.com/app", Version: "v0.1.0", Module: "ex.com/dep", From: "v1.2.0", Candidates: []string{"v1.4.0", "v1.3.0"}}, // newest first, cut at 2
		{Consumer: "ex.com/app", Version: "v0.1.0", Module: "ex.com/v2dep/v2", From: "v2.0.0", Candidates: []string{"v2.1.0"}},
	} // indirect, already newest and not in the sample are left out
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	all, _ := Upgrades(Consumer{Module: "ex.com/app", Version: "v0.1.0"}, gomod, mods, 0)
	if len(all[0].Candidates) != 3 {
		t.Errorf("n=0 kept %v, want all three newer releases", all[0].Candidates)
	}
}

func TestStatementEnd(t *testing.T) {
	src := []byte(`package p

func f() {
	r, err := g(
		"a",
	)
	if err := h(r,
		1); err != nil {
		return
	}
	k := func() {
		x()
	}
	for i := range xs {
		y(i)
	}
	z()
}

var v = T{
	A: 1,
}
`)
	for line, want := range map[int]int{
		4:  6,  // call over three lines
		5:  6,  // an argument line belongs to the same statement
		7:  8,  // if header ends where the body opens
		9:  9,  // statement inside the if body
		11: 11, // closure on the line, its body is not part of it
		12: 12,
		14: 14, // range header
		15: 15,
		17: 17, // one line call
		20: 22, // package level composite literal
		1:  1,  // package clause, no statement
	} {
		if got := StatementEnd(src, line); got != want {
			t.Errorf("line %d: got %d want %d", line, got, want)
		}
	}
	if got := StatementEnd([]byte("not go"), 3); got != 3 {
		t.Errorf("unparsable file: got %d want 3", got)
	}
}

func rep(module string, raw int, hits []impact.Hit, unused int) *impact.Report {
	r := &impact.Report{Module: module, From: "v1.0.0", To: "v1.1.0", Breaking: raw, Hits: hits}
	for i := 0; i < unused; i++ {
		r.Unused = append(r.Unused, drift.Change{})
	}
	return r
}

func hit(file string, line int, pkg, sym string) impact.Hit {
	return impact.Hit{Ref: usage.Ref{File: file, Line: line}, Change: drift.Change{Package: pkg, Symbol: sym, Kind: drift.KindRemoved}}
}

func TestScore(t *testing.T) {
	reps := []*impact.Report{
		rep("ex.com/d", 3, []impact.Hit{
			hit("a.go", 10, "ex.com/d", "X"),
			hit("a.go", 10, "ex.com/d", "Y"), // same line twice, one predicted line
			hit("a.go", 20, "ex.com/d", "Z"),
			hit("b.go", 5, "ex.com/d", "X"),
		}, 0),
		rep("ex.com/e", 2, []impact.Hit{hit("a.go", 30, "ex.com/e", "")}, 1), // whole package removed
	}
	errs := []warnings.BuildError{
		{File: "a.go", Line: 10, Msg: "undefined: d.X"},
		{File: "a.go", Line: 10, Msg: "undefined: d.Y"}, // same line, counts once
		{File: "a.go", Line: 12, Msg: "not enough arguments"},
		{File: "c.go", Line: 7, Msg: "cannot use"},
		{File: "ex.com/f@v1.0.0/f.go", Line: 1, Outside: true},
	}
	span := func(file string, line int) int {
		if file == "a.go" && line == 10 {
			return 12 // a.go:10 starts a statement that ends on 12
		}
		return line
	}
	r := Score(reps, errs, span)
	// predicted a.go:10 (to 12), a.go:20, a.go:30, b.go:5
	// error lines a.go:10, a.go:12, c.go:7, one outside
	// tp a.go:10; fp a.go:20 a.go:30 b.go:5; fn c.go:7; a.go:12 matched only by the span
	if len(r.Predicted) != 4 || r.ErrLines != 3 || r.Outside != 1 || r.Spanned != 1 {
		t.Errorf("predicted %d error lines %d outside %d spanned %d, want 4 3 1 1", len(r.Predicted), r.ErrLines, r.Outside, r.Spanned)
	}
	if len(r.TP) != 1 || r.TP[0].Line != 10 || r.TP[0].End != 12 {
		t.Errorf("tp %+v", r.TP)
	}
	if len(r.FP) != 3 || len(r.FN) != 1 || r.FN[0].File != "c.go" {
		t.Errorf("fp %+v fn %+v", r.FP, r.FN)
	}
	if got := r.Predicted[0].Symbols; !reflect.DeepEqual(got, []string{"ex.com/d.X: removed", "ex.com/d.Y: removed"}) {
		t.Errorf("symbols %q", got)
	}
	if got := r.Predicted[2].Symbols; !reflect.DeepEqual(got, []string{"ex.com/e: package removed"}) {
		t.Errorf("package symbol %q", got)
	}
	if r.Raw() != 5 || r.Diffs[1].Matched != 1 {
		t.Errorf("raw %d matched %d, want 5 and 1", r.Raw(), r.Diffs[1].Matched)
	}

	strict := Score(reps, errs, nil)
	if len(strict.TP) != 1 || len(strict.FN) != 2 || strict.Spanned != 0 {
		t.Errorf("same line rule: tp %d fn %d spanned %d, want 1 2 0", len(strict.TP), len(strict.FN), strict.Spanned) // a.go:12 is missed now
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestTally(t *testing.T) {
	line := func(n int) []Line { return make([]Line, n) }
	rs := []Result{
		{Status: StatusMeasured, Upgrade: Upgrade{Consumer: "c1"}, Predicted: line(3), TP: line(2), FP: line(1), ErrLines: 2, Diffs: []ModDiff{{Raw: 4}}}, // warned, own code fails
		{Status: StatusMeasured, Upgrade: Upgrade{Consumer: "c1"}, Predicted: line(1), FP: line(1), Diffs: []ModDiff{{Raw: 1}}},                           // warned, builds
		{Status: StatusMeasured, Upgrade: Upgrade{Consumer: "c2"}, ErrLines: 1, FN: []warnings.BuildError{{}}, Diffs: []ModDiff{{Raw: 2}}},                // silent, own code fails
		{Status: StatusMeasured, Upgrade: Upgrade{Consumer: "c2"}, Outside: 3},                                                                            // silent, fails in another module, no raw change
		{Status: StatusMeasured, Upgrade: Upgrade{Consumer: "c3"}, Diffs: []ModDiff{{Raw: 7}}},                                                            // silent, builds, raw warns
		{Status: StatusMeasured, Upgrade: Upgrade{Consumer: "c3"}},                                                                                        // silent, builds
		{Status: StatusBaseline, Upgrade: Upgrade{Consumer: "c4"}, Note: "go build: x.go:1:1: undefined: y"},                                              // not counted
	}
	s := Tally(rs)
	if s.Upgrades != 7 || s.Measured != 6 || s.Consumers != 3 {
		t.Errorf("upgrades %d measured %d consumers %d", s.Upgrades, s.Measured, s.Consumers)
	}
	if s.Reasons["baseline-fails: a release does not type-check"] != 1 {
		t.Errorf("reasons %v", s.Reasons)
	}
	// lines: tp 2, fp 2, fn 1 -> precision 2/4, recall 2/3
	if s.Lines.TP != 2 || s.Lines.FP != 2 || s.Lines.FN != 1 || !near(s.Lines.Precision.Rate, 0.5) || !near(s.Lines.Recall.Rate, 2.0/3) {
		t.Errorf("lines %+v", s.Lines)
	}
	// build anywhere: warned+fails 1, warned+builds 1, silent+fails 2, silent+builds 2
	if b := s.Build; b.TP != 1 || b.FP != 1 || b.FN != 2 || b.TN != 2 || !near(b.Precision.Rate, 0.5) || !near(b.Recall.Rate, 1.0/3) {
		t.Errorf("build %+v", b)
	}
	// own code: the outside only failure counts as builds here
	if o := s.OwnCode; o.TP != 1 || o.FP != 1 || o.FN != 1 || o.TN != 3 {
		t.Errorf("own code %+v", o)
	}
	// raw: warns on 4, 1, 2, 7; fails are the first three plus the outside one
	if r := s.RawBuild; r.TP != 2 || r.FP != 2 || r.FN != 1 || r.TN != 1 || !near(r.Recall.Rate, 2.0/3) {
		t.Errorf("raw %+v", r)
	}
	if s.Lines.Precision.Low <= 0 || s.Lines.Precision.High >= 1 {
		t.Errorf("wilson interval %+v", s.Lines.Precision) // 2 of 4 has an interval strictly inside 0..1
	}
}

func TestMarkdown(t *testing.T) {
	rs := []Result{
		{Upgrade: Upgrade{Consumer: "ex.com/c", Version: "v1.0.0", Module: "ex.com/d"}, Selected: "v1.0.0", To: "v1.2.0", Status: StatusMeasured,
			Diffs:     []ModDiff{{Module: "ex.com/d", Raw: 3, Matched: 1}},
			Predicted: []Line{{File: "a.go", Line: 4, End: 4, Symbols: []string{"ex.com/d.X: removed"}}, {File: "a.go", Line: 9, End: 9, Symbols: []string{"ex.com/d.I.M: added"}}},
			TP:        []Line{{File: "a.go", Line: 4, End: 4, Symbols: []string{"ex.com/d.X: removed"}}},
			FP:        []Line{{File: "a.go", Line: 9, End: 9, Symbols: []string{"ex.com/d.I.M: added"}}},
			FN:        []warnings.BuildError{{File: "b.go", Line: 2, Col: 5, Msg: "cannot use x | y"}},
			ErrLines:  2,
		},
		{Upgrade: Upgrade{Consumer: "ex.com/c", Version: "v1.0.0", Module: "ex.com/e"}, Selected: "v0.1.0", To: "v0.3.0", Status: StatusMeasured,
			Diffs: []ModDiff{{Module: "ex.com/e", Raw: 2}}, Outside: 1,
			Errors: []warnings.BuildError{{File: "ex.com/f@v1.0.0/f.go", Line: 3, Col: 1, Msg: "undefined: e.Z", Outside: true}}},
		{Upgrade: Upgrade{Consumer: "ex.com/c", Version: "v1.0.0", Module: "ex.com/q"}, Status: StatusMeasured}, // nothing to say, no row
		{Upgrade: Upgrade{Consumer: "ex.com/z", Version: "v0.1.0", Module: "ex.com/d"}, Status: StatusNoTarget, Note: "go get refused every candidate: v1.2.0: requires go >= 1.24"},
	}
	o := &Output{Candidates: 6, Go: "1.23.4", Summary: Tally(rs), Results: rs}
	var b strings.Builder
	if err := Markdown(&b, o); err != nil {
		t.Fatal(err)
	}
	md := b.String()
	for _, want := range []string{
		"Upgrades: 4 (go 1.23.4, newest of 6 releases go get could apply); measured 3 in 1 consumers.",
		"Not measured: no-target 1.\n- no-target: needs newer go: 1\n",
		"| reported | 1 | 1 |\n| not reported | 1 | - |",
		"- Precision: 1 of 2, 50.0% (95% CI 9.5%-90.5%)",
		"| impact warns | 1 | 0 | 1 | 0 |",
		"| impact silent | 1 | 1 | 0 | 2 |",
		"| ex.com/c v1.0.0 | ex.com/d v1.0.0..v1.2.0 | 3 | 1 | 2 | 2 | 1 | 1 | 1 | 0 |",
		"- silent, fails: ex.com/c v1.0.0, ex.com/e v0.1.0..v0.3.0, 0 own error lines, 1 errors in other modules",
		"- ex.com/c v1.0.0, ex.com/d..v1.2.0: `a.go:4` ex.com/d.X: removed",
		"- ex.com/c v1.0.0, ex.com/d..v1.2.0: `a.go:9` ex.com/d.I.M: added",
		"- ex.com/c v1.0.0, ex.com/d..v1.2.0: `b.go:2:5` cannot use x \\| y", // pipes escaped for the table renderer
		"`ex.com/f@v1.0.0/f.go:3:1` undefined: e.Z",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in\n%s", want, md)
		}
	}
	if strings.Contains(md, "ex.com/q") {
		t.Error("quiet upgrade got a row")
	}
}

// TestFixtureAgainstCompiler splits the Parse call of the impact fixture over three lines, upgrades meter and
// runs the real go build: the compiler puts the Parse error on the argument line, one below the reference
func TestFixtureAgainstCompiler(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	fx := filepath.Join("..", "..", "testdata", "fixtures", "impact")
	tmp := t.TempDir()
	for _, f := range []string{"app/main.go", "meter/v1.0.0/go.mod", "meter/v1.0.0/meter.go", "meter/v1.1.0/go.mod", "meter/v1.1.0/meter.go"} {
		b, err := os.ReadFile(filepath.Join(fx, filepath.FromSlash(f)))
		if err != nil {
			t.Fatal(err)
		}
		if f == "app/main.go" {
			old := `meter.Parse("12.5 kWh")`
			if !strings.Contains(string(b), old) {
				t.Fatal("fixture changed, the Parse call is not on one line any more")
			}
			b = []byte(strings.Replace(string(b), old, "meter.Parse(\n\t\t\"12.5 kWh\",\n\t)", 1))
		}
		dst := filepath.Join(tmp, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join(tmp, "app")
	gomod := func(v string) {
		s := "module example.com/app\n\ngo 1.21\n\nrequire example.com/meter " + v + "\n\nreplace example.com/meter => ../meter/" + v + "\n"
		if err := os.WriteFile(filepath.Join(app, "go.mod"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gomod("v1.0.0")
	use, err := usage.Load(app, usage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	load := func(v string) *surface.Surface {
		s, err := surface.Load(filepath.Join(tmp, "meter", v), "example.com/meter", v)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	reps := []*impact.Report{impact.Build(use, drift.Compare(load("v1.0.0"), load("v1.1.0")))}

	gomod("v1.1.0")
	cmd := exec.Command("go", "build", "-gcflags=-e", "./...")
	cmd.Dir = app
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOWORK=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0", "GOPROXY=off")
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("build after the upgrade passed, want four errors:\n%s", out)
	}
	errs, _ := warnings.ParseBuild(string(out), app, "")

	// hand worked: reported lines 15 (Parse, statement 15-17), 22 (Scale), 25 (Label), 26 (Source)
	// compiler error lines 16 (not enough arguments, at the last argument), 22, 25, 26
	r := Score(reps, errs, Spans(app))
	var lines []int
	for _, l := range r.Predicted {
		lines = append(lines, l.Line)
	}
	if !reflect.DeepEqual(lines, []int{15, 22, 25, 26}) || r.Predicted[0].End != 17 {
		t.Fatalf("predicted %+v, want lines 15 (to 17) 22 25 26", r.Predicted)
	}
	if len(r.TP) != 4 || len(r.FP) != 0 || len(r.FN) != 0 || r.ErrLines != 4 || r.Spanned != 1 {
		t.Errorf("statement rule: tp %d fp %d fn %+v error lines %d spanned %d, want 4 0 none 4 1\n%s", len(r.TP), len(r.FP), r.FN, r.ErrLines, r.Spanned, out)
	}
	strict := Score(reps, errs, nil)
	if len(strict.TP) != 3 || len(strict.FP) != 1 || len(strict.FN) != 1 || strict.FN[0].Line != 16 {
		t.Errorf("same line rule: tp %d fp %d fn %+v, want 3 1 [line 16]", len(strict.TP), len(strict.FP), strict.FN)
	}
}

func TestStoppedAtLoad(t *testing.T) {
	for msg, want := range map[string]bool{
		"cannot find module providing package github.com/prometheus/common/promlog: module lookup disabled by GOPROXY=off": true, // real line from the node_exporter run
		"no required module provides package ex.com/gone; to add it:":                                                      true,
		"missing go.sum entry for module providing package ex.com/x (imported by ex.com/c)":                                true,
		"undefined: meter.Max":                        false,
		"not enough arguments in call to meter.Parse": false,
	} {
		if got := LoadError(msg); got != want {
			t.Errorf("LoadError(%q) = %v want %v", msg, got, want)
		}
	}
	reps := []*impact.Report{rep("ex.com/common", 2, []impact.Hit{
		hit("main.go", 40, "ex.com/common/promlog", ""), // use of the removed package
		hit("collector/x.go", 9, "ex.com/procfs", "Host.Name"),
	}, 0)}
	errs := []warnings.BuildError{{File: "main.go", Line: 26, Col: 2, Msg: "cannot find module providing package ex.com/common/promlog: module lookup disabled by GOPROXY=off"}}
	r := Score(reps, errs, nil)
	r.Status = StatusMeasured
	if !r.Stopped || !r.Failed() || !r.Warned() {
		t.Fatalf("stopped %v failed %v warned %v, want all true", r.Stopped, r.Failed(), r.Warned())
	}
	ok := Result{Status: StatusMeasured, Predicted: make([]Line, 1), FP: make([]Line, 1)}
	s := Tally([]Result{r, ok})
	// the stopped build counts per upgrade (warned, fails) but its 2 reported lines and 1 import error stay out of the line table
	if s.Stopped != 1 || s.StoppedPredicted != 2 || s.Lines.FP != 1 || s.Lines.FN != 0 || s.Lines.TP != 0 {
		t.Errorf("stopped %d predicted %d lines %+v", s.Stopped, s.StoppedPredicted, s.Lines)
	}
	if s.Build.TP != 1 || s.Build.FP != 1 {
		t.Errorf("build %+v, want tp 1 fp 1", s.Build)
	}
	var b strings.Builder
	if err := Markdown(&b, &Output{Summary: s, Results: []Result{{Upgrade: Upgrade{Consumer: "ex.com/c", Version: "v1.0.0", Module: "ex.com/common"}, To: "v0.66.1", Status: StatusMeasured, Stopped: true, Predicted: r.Predicted, Errors: errs, ErrLines: 1, Diffs: r.Diffs}}}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Left out of the line counts: 1 upgrades whose build stopped at an import",
		"- ex.com/c v1.0.0, ex.com/common..v0.66.1: `main.go:26:2` cannot find module providing package ex.com/common/promlog",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("missing %q in\n%s", want, b.String())
		}
	}
}
