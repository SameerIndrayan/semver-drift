package versions

import (
	"reflect"
	"testing"
)

func TestClassify(t *testing.T) {
	cases := []struct {
		old, new string
		want     Step
	}{
		{"v1.2.3", "v1.2.4", StepPatch},
		{"v1.2.9", "v1.3.0", StepMinor},
		{"v1.9.0", "v2.0.0", StepMajor},
		{"v0.4.1", "v0.5.0", StepV0},
		{"v0.9.9", "v1.0.0", StepV0}, // the old side has no promise
		{"v1.0.0", "v1.1.0-rc.1", StepPrerelease},
		{"v1.1.0-rc.1", "v1.1.0", StepPrerelease},
		{"v1.0.0", "v1.0.1-0.20240101000000-abcdefabcdef", StepPrerelease},
		{"v1.2.0", "v1.1.0", StepInvalid}, // decreasing
		{"v1.2.0", "v1.2.0", StepInvalid}, // equal
		{"1.2.0", "v1.3.0", StepInvalid},  // missing v
	}
	for _, c := range cases {
		if got := Classify(c.old, c.new); got != c.want {
			t.Errorf("Classify(%s, %s) = %s, want %s", c.old, c.new, got, c.want)
		}
	}
}

func TestPromised(t *testing.T) {
	for s, want := range map[Step]bool{StepPatch: true, StepMinor: true, StepMajor: false, StepV0: false, StepPrerelease: false} {
		if s.Promised() != want {
			t.Errorf("%s.Promised() = %v", s, !want)
		}
	}
}

func TestReleasesSortsAndFilters(t *testing.T) {
	// The proxy returns versions in no particular order.
	list := []string{
		"v1.10.0", "v1.2.0", "v1.9.1", "v0.0.1", "",
		"v1.3.0-beta.1",                      // pre-release
		"v0.0.0-20190101000000-0123456789ab", // pseudo-version
		"v2.0.0+incompatible",                // no /v2 path
		"v1.2",                               // not canonical
		"v1.2.0",                             // duplicate
		"v1.4.0", "v1.4.1",
	}
	got := Releases("example.com/m", list, []Retraction{{Low: "v1.4.0", High: "v1.4.1"}})
	want := []string{"v0.0.1", "v1.2.0", "v1.9.1", "v1.10.0"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Releases = %v, want %v", got, want)
	}
}

func TestPairs(t *testing.T) {
	got := Pairs("example.com/m", []string{"v0.9.0", "v1.0.0", "v1.0.1", "v1.1.0"})
	want := []Pair{
		{"v0.9.0", "v1.0.0", StepV0},
		{"v1.0.0", "v1.0.1", StepPatch},
		{"v1.0.1", "v1.1.0", StepMinor},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Pairs = %+v, want %+v", got, want)
	}
	if Pairs("example.com/m", []string{"v1.0.0"}) != nil {
		t.Fatal("one release has no pairs")
	}
}

func TestParseRetractions(t *testing.T) {
	gomod := []byte(`module example.com/m

go 1.21

retract v1.0.5 // published by mistake

retract (
	[v1.1.0, v1.1.3]
	v1.2.0
)
`)
	got, err := ParseRetractions(gomod)
	if err != nil {
		t.Fatal(err)
	}
	want := []Retraction{{"v1.0.5", "v1.0.5"}, {"v1.1.0", "v1.1.3"}, {"v1.2.0", "v1.2.0"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	rel := Releases("example.com/m", []string{"v1.0.4", "v1.0.5", "v1.1.2", "v1.1.4", "v1.2.0"}, got)
	if !reflect.DeepEqual(rel, []string{"v1.0.4", "v1.1.4"}) {
		t.Fatalf("retracted versions kept: %v", rel)
	}
}

func TestMajorSuffixAndPath(t *testing.T) {
	if s := MajorSuffix("github.com/spf13/cobra"); s != "" {
		t.Errorf("plain path suffix = %q", s)
	}
	if s := MajorSuffix("github.com/go-chi/chi/v5"); s != "v5" {
		t.Errorf("v5 path suffix = %q", s)
	}
	if s := MajorSuffix("gopkg.in/yaml.v3"); s != "v3" {
		t.Errorf("gopkg.in suffix = %q", s)
	}
	cases := []struct {
		path, v string
		want    bool
	}{
		{"github.com/go-chi/chi/v5", "v5.0.12", true},
		{"github.com/go-chi/chi/v5", "v4.1.2", false},
		{"github.com/spf13/cobra", "v1.8.0", true},
		{"github.com/spf13/cobra", "v0.0.5", true},
		{"github.com/spf13/cobra", "v2.0.0", false},
		// The go command accepts +incompatible under a plain path ...
		{"github.com/coreos/go-oidc", "v2.2.1+incompatible", true},
		// ... but never under a /vN or gopkg.in path.
		{"github.com/go-chi/chi/v5", "v5.0.0+incompatible", false},
		{"gopkg.in/yaml.v2", "v2.4.0", true},
		{"gopkg.in/yaml.v2", "v3.0.1", false},
		{"gopkg.in/yaml.v3", "v2.4.0", false},
		{"gopkg.in/yaml.v2", "v0.9.0", false},
		{"not a path", "v1.0.0", false},
	}
	for _, c := range cases {
		if got := MatchesPath(c.path, c.v); got != c.want {
			t.Errorf("MatchesPath(%s, %s) = %v", c.path, c.v, got)
		}
	}
	if s := MajorSuffix("gopkg.in/check.v1-unstable"); s != "v1-unstable" {
		t.Errorf("gopkg.in unstable suffix = %q", s)
	}
}

func TestInPathAndClassifyIn(t *testing.T) {
	// InPath is MatchesPath without +incompatible: the study keeps only
	// versions on the path's own compatibility line.
	if InPath("github.com/coreos/go-oidc", "v2.2.1+incompatible") {
		t.Error("+incompatible accepted as a release of a plain path")
	}
	cases := []struct {
		path, old, new string
		want           Step
	}{
		{"github.com/robfig/cron/v3", "v3.0.0", "v3.0.1", StepPatch},
		{"gopkg.in/yaml.v2", "v2.2.8", "v2.3.0", StepMinor},
		{"github.com/go-logr/logr", "v0.4.0", "v1.0.0", StepV0},
		// Across two paths: a v2 tag is not a release of the /v3 path.
		{"github.com/robfig/cron/v3", "v1.2.0", "v3.0.0", StepInvalid},
		{"gopkg.in/yaml.v2", "v2.4.0", "v3.0.0", StepInvalid},
		{"github.com/coreos/go-oidc", "v2.1.0+incompatible", "v2.2.0+incompatible", StepInvalid},
		// Plain Classify would call the last one a minor step.
	}
	for _, c := range cases {
		if got := ClassifyIn(c.path, c.old, c.new); got != c.want {
			t.Errorf("ClassifyIn(%s, %s, %s) = %s, want %s", c.path, c.old, c.new, got, c.want)
		}
	}
	if got := Classify("v2.1.0+incompatible", "v2.2.0+incompatible"); got != StepMinor {
		t.Errorf("Classify without a path = %s", got)
	}
	// A /vN path and a stray tag from another major in the same list.
	got := Releases("github.com/robfig/cron/v3", []string{"v3.0.1", "v1.2.0", "v3.0.0", "v2.0.0+incompatible"}, nil)
	if !reflect.DeepEqual(got, []string{"v3.0.0", "v3.0.1"}) {
		t.Errorf("Releases on /v3 path = %v", got)
	}
}

func TestCheckUpgrade(t *testing.T) {
	cases := []struct {
		old, new string
		ok       bool
	}{
		{"v1.0.0", "v1.1.0", true},
		{"v0.9.9", "v1.0.0", true},
		{"v1.0.0-rc.1", "v1.0.0", true},                          // rc sorts before the release
		{"v1.0.0", "v1.0.1-0.20240101000000-abcdefabcdef", true}, // pseudo-versions are canonical
		{"v1.1.0", "v1.0.0", false},                              // reversed
		{"v1.0.0", "v1.0.0", false},                              // same
		{"v1.0.0", "v1.0.0-rc.1", false},                         // rc is older than its release
		{"v1.0", "v1.1", false},                                  // short forms
		{"v1", "v1.1.0", false},                                  // short form on one side
		{"v1.0.0+meta", "v1.1.0", false},                         // build metadata
		{"1.0.0", "v1.1.0", false},                               // no v
		{"", "v1.1.0", false},                                    // empty
		{"v1.0.0", "", false},                                    // empty
		{"v1.0.0", "latest", false},                              // a query, not a version
	}
	for _, c := range cases {
		if err := CheckUpgrade(c.old, c.new); (err == nil) != c.ok {
			t.Errorf("CheckUpgrade(%q, %q) = %v, want ok %v", c.old, c.new, err, c.ok)
		}
	}
}
