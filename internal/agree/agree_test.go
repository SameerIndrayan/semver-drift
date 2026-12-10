package agree

import (
	"bytes"
	"math"
	"strconv"
	"strings"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/study"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

func TestReadCSV(t *testing.T) {
	good := "module,old,new,step,label,note\n" +
		"example.com/a,v1.0.0,v1.0.1,patch,breaking,\"Foo removed, callers break\"\n" +
		"example.com/a,v1.0.1,v1.1.0,minor,compatible,adds Bar\n"
	ls, err := ReadCSV(strings.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	if len(ls) != 2 || ls[0].Note != "Foo removed, callers break" || ls[1].Key() != "example.com/a@v1.0.1..v1.1.0" {
		t.Fatalf("got %+v", ls)
	}

	bad := map[string]string{
		"header":    "mod,old,new,step,label,note\nexample.com/a,v1.0.0,v1.0.1,patch,breaking,x\n",
		"label":     "module,old,new,step,label,note\nexample.com/a,v1.0.0,v1.0.1,patch,maybe,x\n",
		"no note":   "module,old,new,step,label,note\nexample.com/a,v1.0.0,v1.0.1,patch,breaking,  \n",
		"twice":     "module,old,new,step,label,note\nexample.com/a,v1.0.0,v1.0.1,patch,breaking,x\nexample.com/a,v1.0.0,v1.0.1,patch,compatible,y\n",
		"no module": "module,old,new,step,label,note\n,v1.0.0,v1.0.1,patch,breaking,x\n",
		"columns":   "module,old,new,step,label,note\nexample.com/a,v1.0.0,v1.0.1,breaking,x\n",
	}
	for name, in := range bad {
		if _, err := ReadCSV(strings.NewReader(in)); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestWriteThenRead(t *testing.T) {
	ls := []Label{{Module: "example.com/a", Old: "v1.0.0", New: "v1.0.1", Step: "patch", Label: Compatible, Note: "a \"quoted\" note, with a comma"}}
	var b bytes.Buffer
	if err := WriteCSV(&b, ls); err != nil {
		t.Fatal(err)
	}
	got, err := ReadCSV(&b)
	if err != nil || len(got) != 1 || got[0] != ls[0] {
		t.Fatalf("got %+v, %v", got, err)
	}
}

// ten compared pairs worked by hand: tool breaking 5 (3 label breaking, 2 not),
// tool compatible 5 (1 label breaking, 4 not), plus one unknown and one missing
func handStudy() ([]study.Module, []Label) {
	var pairs []study.Pair
	var ls []Label
	add := func(old, new string, tool drift.Status, label string) {
		pairs = append(pairs, study.Pair{Old: old, New: new, Step: versions.StepPatch, Status: tool,
			Changes: []drift.Change{{Symbol: "X", Breaking: true}}})
		ls = append(ls, Label{Module: "example.com/m", Old: old, New: new, Step: "patch", Label: label, Note: "n"})
	}
	add("v1.0.0", "v1.0.1", drift.StatusBreaking, Breaking)
	add("v1.0.1", "v1.0.2", drift.StatusBreaking, Breaking)
	add("v1.0.2", "v1.0.3", drift.StatusBreaking, Breaking)
	add("v1.0.3", "v1.0.4", drift.StatusBreaking, Compatible)
	add("v1.0.4", "v1.0.5", drift.StatusBreaking, Compatible)
	add("v1.0.5", "v1.0.6", drift.StatusCompatible, Breaking)
	add("v1.0.6", "v1.0.7", drift.StatusCompatible, Compatible)
	add("v1.0.7", "v1.0.8", drift.StatusCompatible, Compatible)
	add("v1.0.8", "v1.0.9", drift.StatusCompatible, Compatible)
	add("v1.0.9", "v1.0.10", drift.StatusCompatible, Compatible)
	add("v1.0.10", "v1.0.11", drift.StatusUnknown, Breaking)
	ls = append(ls, Label{Module: "example.com/gone", Old: "v1.0.0", New: "v1.0.1", Label: Compatible, Note: "n"})
	return []study.Module{{Module: "example.com/m", Pairs: pairs}}, ls
}

func near(a, b float64) bool { return math.Abs(a-b) < 5e-4 }

func TestCompareByHand(t *testing.T) {
	ms, ls := handStudy()
	r := Compare(ls, ms)
	if r.Labelled != 12 || r.Compared != 10 || len(r.Skipped) != 2 {
		t.Fatalf("labelled %d compared %d skipped %d", r.Labelled, r.Compared, len(r.Skipped))
	}
	if r.BothBreaking != 3 || r.OverWarn != 2 || r.Missed != 1 || r.BothCompatible != 4 {
		t.Fatalf("table %d %d %d %d", r.BothBreaking, r.OverWarn, r.Missed, r.BothCompatible)
	}
	// agreement 7/10; wilson by hand: center 0.6445, half 0.2477
	if a := r.Agreement; a.K != 7 || a.N != 10 || !near(a.Low, 0.3968) || !near(a.High, 0.8922) {
		t.Errorf("agreement %+v", a)
	}
	// po 0.7, tool says breaking 0.5, label 0.4, pe 0.5*0.4+0.5*0.6 = 0.5, kappa (0.7-0.5)/0.5
	if !near(r.Kappa, 0.4) {
		t.Errorf("kappa %v", r.Kappa)
	}
	if r.FlaggedBreak.K != 3 || r.FlaggedBreak.N != 5 || r.ClearedCompat.K != 4 || r.ClearedCompat.N != 5 {
		t.Errorf("rates %+v %+v", r.FlaggedBreak, r.ClearedCompat)
	}
	if len(r.Disagreements) != 3 {
		t.Fatalf("disagreements %d", len(r.Disagreements))
	}
	for i, want := range []string{"v1.0.3", "v1.0.4", "v1.0.5"} { // in label order
		if d := r.Disagreements[i]; d.Old != want || len(d.Changes) != 1 || d.Agrees() {
			t.Errorf("disagreement %d: %+v", i, d)
		}
	}
	if !r.Skipped[1].Missing || r.Skipped[0].Missing || r.Skipped[0].Tool != drift.StatusUnknown {
		t.Errorf("skipped %+v", r.Skipped)
	}
}

func TestKappaEdges(t *testing.T) {
	if k := kappa(0, 0, 0, 0); k != 0 {
		t.Errorf("empty %v", k)
	}
	if k := kappa(0, 0, 0, 9); k != 1 { // everyone says compatible
		t.Errorf("all compatible %v", k)
	}
	if k := kappa(5, 0, 0, 5); !near(k, 1) {
		t.Errorf("perfect %v", k)
	}
	if k := kappa(0, 5, 5, 0); !near(k, -1) { // always the opposite
		t.Errorf("opposite %v", k)
	}
	// tool says breaking half the time, label a quarter, cells match independence: kappa 0
	if k := kappa(1, 3, 1, 3); !near(k, 0) {
		t.Errorf("independent %v", k)
	}
}

func TestMarkdownByHand(t *testing.T) {
	ms, ls := handStudy()
	var b bytes.Buffer
	if err := Markdown(&b, Compare(ls[:5], ms)); err != nil { // first five: 3 agree, 2 over warn
		t.Fatal(err)
	}
	want := `Labelled pairs: 5; compared: 5.

| tool says | label breaking | label compatible | total |
|---|---:|---:|---:|
| breaking | 3 | 2 | 5 |
| compatible | 0 | 0 | 0 |
| total | 3 | 2 | 5 |

- Agreement: 3 of 5, 60.0% (95% CI 23.1%-88.2%).
- Cohen's kappa: 0.00.
- Pairs the tool calls breaking that break callers by hand label: 3 of 5, 60.0% (95% CI 23.1%-88.2%).
- Pairs the tool calls compatible that are compatible by hand label: n/a (no pairs).

Disagreements (2):

| module | pair | step | tool | label | note |
|---|---|---|---|---|---|
| example.com/m | v1.0.3..v1.0.4 | patch | breaking | compatible | n |
| example.com/m | v1.0.4..v1.0.5 | patch | breaking | compatible | n |
`
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

func drawStudy() []study.Module {
	mk := func(mod string, n int, st drift.Status, step versions.Step) study.Module {
		m := study.Module{Module: mod}
		for i := 0; i < n; i++ {
			m.Pairs = append(m.Pairs, study.Pair{Old: "v1.0." + itoa(i), New: "v1.0." + itoa(i+1), Step: step, Status: st})
		}
		return m
	}
	return []study.Module{
		mk("example.com/big", 30, drift.StatusBreaking, versions.StepMinor),
		mk("example.com/b1", 3, drift.StatusBreaking, versions.StepPatch),
		mk("example.com/b2", 3, drift.StatusBreaking, versions.StepPatch),
		mk("example.com/c1", 5, drift.StatusCompatible, versions.StepPatch),
		mk("example.com/c2", 5, drift.StatusCompatible, versions.StepMinor),
		mk("example.com/v0", 9, drift.StatusBreaking, versions.StepV0),
		mk("example.com/unk", 9, drift.StatusUnknown, versions.StepPatch),
	}
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestDraw(t *testing.T) {
	ms := drawStudy()
	got := Draw(ms, 5, 2, "s")
	// breaking pool caps at 2 per module: big 2, b1 2, b2 2 is 6, so 5 drawn; compatible 2+2 = 4 only
	if len(got) != 9 {
		t.Fatalf("drew %d: %+v", len(got), got)
	}
	per := map[string]int{}
	for _, l := range got {
		per[l.Module]++
		if l.Label != "" || l.Note != "" {
			t.Errorf("label filled in: %+v", l)
		}
	}
	if per["example.com/v0"] != 0 || per["example.com/unk"] != 0 {
		t.Errorf("v0 or unknown drawn: %v", per)
	}
	if per["example.com/c1"] != 2 || per["example.com/c2"] != 2 {
		t.Errorf("compatible per module %v", per)
	}
	for m, n := range per {
		if n > 2 {
			t.Errorf("%s drawn %d times", m, n)
		}
	}
	again := Draw(ms, 5, 2, "s")
	for i := range got {
		if got[i] != again[i] {
			t.Fatalf("same seed, different draw at %d", i)
		}
	}
	for i := 1; i < len(got); i++ { // sorted by module, then release
		if got[i-1].Module > got[i].Module {
			t.Errorf("not sorted: %v before %v", got[i-1].Key(), got[i].Key())
		}
	}
}

func TestDrawDependsOnSeed(t *testing.T) {
	ms := []study.Module{{Module: "example.com/big"}}
	for i := 0; i < 40; i++ {
		ms[0].Pairs = append(ms[0].Pairs, study.Pair{Old: "v1.0." + itoa(i), New: "v1.0." + itoa(i+1), Step: versions.StepPatch, Status: drift.StatusBreaking})
	}
	a, b := Draw(ms, 1, 1, "one"), Draw(ms, 1, 1, "two")
	if len(a) != 1 || len(b) != 1 || a[0] == b[0] { // 1 in 40 chance of a clash for an arbitrary seed pair, these two differ
		t.Errorf("draws %v %v", a, b)
	}
}
