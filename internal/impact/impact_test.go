package impact

import (
	"bytes"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/surface"
	"github.com/SameerIndrayan/semver-drift/internal/usage"
)

var fx = filepath.Join("..", "..", "testdata", "fixtures", "impact")

func fixtureReport(t *testing.T) *Report {
	t.Helper()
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
	return Build(res, drift.Compare(load("v1.0.0"), load("v1.1.0")))
}

// the table in testdata/fixtures/impact/README.md, lines checked against go build after the real upgrade
func TestFixtureHits(t *testing.T) {
	r := fixtureReport(t)
	var got []string
	for _, h := range r.Hits {
		got = append(got, fmt.Sprintf("%s:%d:%d %s %s %s", h.File, h.Line, h.Col, h.Change.Symbol, h.Change.Kind, h.Match))
	}
	want := []string{
		"main.go:15:18 Parse signature-changed symbol",
		"main.go:20:14 Reading.Scale removed symbol", // method value
		"main.go:23:16 Base.Label removed symbol",    // promoted through sensor.base
		"main.go:24:16 Source.Close added interface", // fixed stops implementing source
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("hits\ngot:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if r.Breaking != 5 || r.Refs != 12 || r.Symbols() != 4 {
		t.Errorf("breaking %d refs %d symbols %d, want 5 12 4", r.Breaking, r.Refs, r.Symbols()) // label once not three times
	}
	if len(r.Unused) != 1 || r.Unused[0].Symbol != "Max" {
		t.Errorf("unused = %+v, want only Max", r.Unused)
	}
	if !r.Affected() || r.Status != drift.StatusBreaking || r.From != "v1.0.0" || r.To != "v1.1.0" || r.Project != "example.com/app" {
		t.Errorf("header %+v", r)
	}
	for _, h := range r.Hits {
		if h.Symbol == "Format" || h.Symbol == "Source.Read" {
			t.Errorf("unchanged symbol reported: %+v", h)
		}
	}
}

func TestFixtureText(t *testing.T) {
	r := fixtureReport(t)
	r.Replace = "../meter/v1.0.0"
	var b bytes.Buffer
	if err := Text(&b, r); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"example.com/meter v1.0.0 -> v1.1.0 (minor step) in example.com/app\n",
		"note: go.mod replaces example.com/meter with ../meter/v1.0.0",
		"main.go:20:14  meter.Reading.Scale  removed",
		"method value",
		"promoted via Base",
		"breaks only if your types implement Source",
		"4 places in your code hit 4 of 5 incompatible changes (12 references to the module)\n",
		"not used here: meter.Max\n",
		"BREAKS: the upgrade changes symbols you use\n",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("text lacks %q:\n%s", want, b.String())
		}
	}
}

// the rules one at a time on made up refs
func TestMatch(t *testing.T) {
	ref := func(pkg, sym string) usage.Ref { return usage.Ref{Package: pkg, Symbol: sym} }
	ch := func(pkg, sym string, k drift.Kind) drift.Change {
		return drift.Change{Package: pkg, Symbol: sym, Kind: k, Breaking: true}
	}
	cases := []struct {
		name string
		ref  usage.Ref
		c    drift.Change
		want string
	}{
		{"same symbol", ref("m", "F"), ch("m", "F", drift.KindRemoved), MatchSymbol},
		{"other package same name", ref("m/a", "F"), ch("m", "F", drift.KindRemoved), ""},
		{"method of a removed type", ref("m", "T.M"), ch("m", "T", drift.KindRemoved), MatchType},
		{"field of a changed type", ref("m", "T.F"), ch("m", "T", drift.KindTypeChanged), MatchType},
		{"prefix is not the type", ref("m", "Tx.M"), ch("m", "T", drift.KindRemoved), ""},
		{"removed method does not hit its type", ref("m", "T"), ch("m", "T.M", drift.KindRemoved), ""},
		{"removed method does not hit a sibling", ref("m", "T.N"), ch("m", "T.M", drift.KindRemoved), ""},
		{"interface gained a method", ref("m", "I"), ch("m", "I.M", drift.KindAdded), MatchInterface},
		{"calls of other interface methods are fine", ref("m", "I.N"), ch("m", "I.M", drift.KindAdded), ""},
		{"package removed", ref("m/a", "F"), ch("m/a", "", drift.KindRemoved), MatchPackage},
	}
	for _, c := range cases {
		if got := match(c.ref, c.c); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestBuildIgnoresOtherModules(t *testing.T) {
	res := &usage.Result{Module: "a", Refs: []usage.Ref{
		{Module: "m", Package: "m", Symbol: "F", File: "x.go", Line: 3},
		{Module: "other", Package: "m", Symbol: "F", File: "x.go", Line: 4}, // cant happen in go but the module check must hold
	}}
	diff := &drift.Report{Module: "m", Old: "v1.0.0", New: "v1.0.1", Status: drift.StatusBreaking,
		Changes: []drift.Change{{Package: "m", Symbol: "F", Kind: drift.KindRemoved, Breaking: true}}}
	r := Build(res, diff)
	if len(r.Hits) != 1 || r.Hits[0].Line != 3 || r.Refs != 1 {
		t.Errorf("hits %+v refs %d", r.Hits, r.Refs)
	}
}

func TestUnknownDiffHasNoHits(t *testing.T) {
	res := &usage.Result{Module: "a", Refs: []usage.Ref{{Module: "m", Package: "m", Symbol: "F"}}}
	diff := &drift.Report{Module: "m", Old: "v1.0.0", New: "v1.1.0", Status: drift.StatusUnknown, Errors: []string{"v1.1.0: no importable packages"}}
	r := Build(res, diff)
	var b bytes.Buffer
	Text(&b, r)
	if r.Affected() || !strings.Contains(b.String(), "UNKNOWN") || !strings.Contains(b.String(), "error: v1.1.0: no importable packages") {
		t.Errorf("unknown diff:\n%s", b.String())
	}
}

func TestRequired(t *testing.T) {
	v, rep, err := Required(filepath.Join(fx, "app"), "example.com/meter")
	if err != nil || v != "v1.0.0" || rep != "../meter/v1.0.0" {
		t.Errorf("got %q %q %v", v, rep, err)
	}
	if _, _, err := Required(filepath.Join(fx, "app"), "example.com/nope"); err == nil || !strings.Contains(err.Error(), "does not require example.com/nope") {
		t.Errorf("missing module: %v", err)
	}
	if _, _, err := Required(fx, "example.com/meter"); err == nil {
		t.Error("dir without go.mod should fail")
	}
}
