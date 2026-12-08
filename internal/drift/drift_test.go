package drift

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/surface"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

func load(t *testing.T, name, mod, version string) *surface.Surface {
	t.Helper()
	dir := filepath.Join("..", "..", "testdata", "fixtures", name)
	if version != "" {
		dir = filepath.Join(dir, version)
	}
	s, err := surface.Load(dir, mod, version)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The expected list is the hand-worked table in
// testdata/fixtures/shapes/README.md.
func TestCompareShapesFixture(t *testing.T) {
	r := Compare(load(t, "shapes", "example.com/shapes", "v1.0.0"), load(t, "shapes", "example.com/shapes", "v1.1.0"))
	const root, units = "example.com/shapes", "example.com/shapes/units"
	want := []Change{
		{root, "Circle", KindRemoved, true, "removed"},
		{root, "Legacy", KindRemoved, true, "removed"},
		{root, "Scale", KindSignatureChanged, true, "changed from func(Shape, int) float64 to func(Shape, float64) float64"},
		{root, "Shape.Perimeter", KindAdded, true, "added"},
		{units, "Pi", KindTypeChanged, true, "changed from untyped float to float64"},
		{root, "Disc", KindAdded, false, "added"},
		{root, "NewSquare", KindAdded, false, "added"},
		{root, "Rect.Label", KindAdded, false, "added"},
		{root, "Rect.Perimeter", KindAdded, false, "added"},
	}
	if !reflect.DeepEqual(r.Changes, want) {
		t.Errorf("changes:\n got %+v\nwant %+v", r.Changes, want)
	}
	if r.Status != StatusBreaking || r.Step != versions.StepMinor || !r.Violation() {
		t.Errorf("status=%s step=%s violation=%v", r.Status, r.Step, r.Violation())
	}
	if len(r.Breaking()) != 5 {
		t.Errorf("breaking = %d, want 5", len(r.Breaking()))
	}
	wantCounts := map[string]int{"removed": 2, "signature-changed": 1, "type-changed": 1, "added": 5}
	if !reflect.DeepEqual(r.Counts, wantCounts) {
		t.Errorf("counts = %v", r.Counts)
	}
	for _, c := range r.Changes {
		if c.Symbol == "Mul" {
			t.Error("internal package change reported")
		}
	}
}

func TestCompareSameReleaseIsCompatible(t *testing.T) {
	a := load(t, "shapes", "example.com/shapes", "v1.0.0")
	b := load(t, "shapes", "example.com/shapes", "v1.0.0")
	b.Version = "v1.0.1"
	r := Compare(a, b)
	if r.Status != StatusCompatible || len(r.Changes) != 0 || r.Violation() {
		t.Errorf("identical API: %+v", r)
	}
}

func TestCompareBrokenIsUnknown(t *testing.T) {
	good := load(t, "shapes", "example.com/shapes", "v1.0.0")
	bad := load(t, "broken", "example.com/broken", "")
	bad.Module, bad.Version = "example.com/shapes", "v1.0.1"
	r := Compare(good, bad)
	if r.Status != StatusUnknown || len(r.Errors) == 0 || r.Violation() {
		t.Errorf("broken release: status=%s errors=%v", r.Status, r.Errors)
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		msg  string
		want Change
	}{
		{"Foo: removed", Change{"m", "Foo", KindRemoved, true, "removed"}},
		{"./a/b.T.M: added", Change{"m/a/b", "T.M", KindAdded, true, "added"}},
		{"./x.V: changed from int to string", Change{"m/x", "V", KindTypeChanged, true, "changed from int to string"}},
		{"F: changed from func() to func(int)", Change{"m", "F", KindSignatureChanged, true, "changed from func() to func(int)"}},
		{"./old: removed", Change{"m/old", "", KindRemoved, true, "removed"}},
		{"package m/yaml: added", Change{"m/yaml", "", KindAdded, true, "added"}},
		{"T: old is comparable, new is not", Change{"m", "T", KindOther, true, "old is comparable, new is not"}},
		{"T: no longer comparable", Change{"m", "T", KindOther, true, "no longer comparable"}},
		{"weird message", Change{"m", "", KindOther, true, "weird message"}},
	}
	for _, c := range cases {
		if got := Parse("m", c.msg, true); got != c.want {
			t.Errorf("Parse(%q) = %+v, want %+v", c.msg, got, c.want)
		}
	}
}
