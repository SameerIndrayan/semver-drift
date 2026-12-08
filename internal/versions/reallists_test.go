package versions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"golang.org/x/mod/module"
)

// These tests run Releases and Pairs on version lists copied unchanged from
// proxy.golang.org on the sample's retrieval date (see testdata/README.md).
// The expected lists below were written out by hand from the raw lists, not
// produced by this code.

type realCase struct {
	path string
	// mod is the go.mod of the highest version in the list, the file the go
	// command reads retractions from ("" when there is nothing to read).
	mod  string
	want []string
	// steps counts the expected pairs by step.
	steps map[Step]int
}

var realCases = []realCase{
	{
		// 134 entries: one pre-release (v0.9.0-pre1) and 36 retracted
		// versions (v0.50.0 and every v1.x tag, including v1.20.99, which
		// exists only to carry the retractions and retracts itself).
		path: "github.com/prometheus/common",
		mod:  "v1.20.99",
		want: []string{
			"v0.1.0", "v0.2.0", "v0.3.0", "v0.4.0", "v0.4.1", "v0.5.0", "v0.6.0", "v0.7.0", "v0.8.0",
			"v0.9.0", "v0.9.1", "v0.9.2", "v0.9.3", "v0.9.4", "v0.10.0", "v0.11.0", "v0.11.1",
			"v0.12.0", "v0.13.0", "v0.14.0", "v0.15.0", "v0.16.0", "v0.17.0", "v0.18.0", "v0.19.0",
			"v0.20.0", "v0.21.0", "v0.22.0", "v0.23.0", "v0.24.0", "v0.25.0", "v0.26.0", "v0.27.0",
			"v0.28.0", "v0.29.0", "v0.30.0", "v0.30.1", "v0.31.0", "v0.31.1", "v0.32.0", "v0.32.1",
			"v0.33.0", "v0.34.0", "v0.35.0", "v0.36.0", "v0.37.0", "v0.37.1", "v0.38.0", "v0.39.0",
			"v0.40.0", "v0.41.0", "v0.42.0", "v0.43.0", "v0.44.0", "v0.45.0", "v0.46.0", "v0.47.0",
			"v0.48.0", "v0.49.0", "v0.51.0", "v0.51.1", "v0.52.2", "v0.52.3", "v0.53.0", "v0.54.0",
			"v0.55.0", "v0.56.0", "v0.57.0", "v0.58.0", "v0.59.0", "v0.59.1", "v0.60.0", "v0.60.1",
			"v0.61.0", "v0.62.0", "v0.63.0", "v0.64.0", "v0.65.0", "v0.66.0", "v0.66.1", "v0.67.0",
			"v0.67.1", "v0.67.2", "v0.67.3", "v0.67.4", "v0.67.5", "v0.68.0", "v0.68.1", "v0.69.0",
			"v0.70.0", "v0.70.1", "v0.71.0", "v0.72.0", "v0.72.1", "v0.73.0", "v0.73.1", "v0.74.0",
		},
		steps: map[Step]int{StepV0: 96},
	},
	{
		// 40 entries; v1.5.0 and v1.5.3 are retracted, so v1.4.9 -> v1.5.1
		// becomes a minor step.
		path: "github.com/fsnotify/fsnotify",
		mod:  "v1.10.1",
		want: []string{
			"v0.8.10", "v0.8.11", "v0.8.12", "v0.8.13", "v0.9.0", "v0.9.1", "v0.9.2", "v0.9.3",
			"v1.0.0", "v1.0.2", "v1.0.3", "v1.0.4", "v1.1.0", "v1.1.1", "v1.2.0", "v1.2.1",
			"v1.2.5", "v1.2.8", "v1.2.9", "v1.2.10", "v1.2.11", "v1.3.0", "v1.3.1", "v1.4.0",
			"v1.4.1", "v1.4.2", "v1.4.7", "v1.4.8", "v1.4.9", "v1.5.1", "v1.5.2", "v1.5.4",
			"v1.6.0", "v1.7.0", "v1.8.0", "v1.9.0", "v1.10.0", "v1.10.1",
		},
		steps: map[Step]int{StepV0: 8, StepMinor: 10, StepPatch: 19},
	},
	{
		// /v3 path; v3.0.0-rc1 is a pre-release.
		path:  "github.com/robfig/cron/v3",
		want:  []string{"v3.0.0", "v3.0.1"},
		steps: map[Step]int{StepPatch: 1},
	},
	{
		// gopkg.in .v2 path: every tag is v2.x.y, and steps inside v2 carry
		// the same promise as inside v1.
		path: "gopkg.in/yaml.v2",
		want: []string{
			"v2.0.0", "v2.1.0", "v2.1.1", "v2.2.0", "v2.2.1", "v2.2.2", "v2.2.3", "v2.2.4",
			"v2.2.5", "v2.2.6", "v2.2.7", "v2.2.8", "v2.3.0", "v2.4.0",
		},
		steps: map[Step]int{StepMinor: 4, StepPatch: 9},
	},
	{
		// 63 entries: 61 are +incompatible (v2 to v9 tags without a /vN
		// path) and v0.0.0-k8s120-rc1 is a pre-release. Kubernetes pins
		// v1.0.0, the only one left.
		path:  "github.com/libopenstorage/openstorage",
		want:  []string{"v1.0.0"},
		steps: map[Step]int{},
	},
	{
		// All 7 tags are +incompatible. Kubernetes pins v2.2.1+incompatible,
		// so this module is in the sample but adds nothing to the study.
		path:  "github.com/coreos/go-oidc",
		want:  nil,
		steps: map[Step]int{},
	},
	{
		// Three -rc1 pre-releases dropped.
		path: "github.com/go-logr/logr",
		want: []string{
			"v0.1.0", "v0.2.0", "v0.2.1", "v0.3.0", "v0.4.0", "v1.0.0", "v1.1.0", "v1.2.0",
			"v1.2.1", "v1.2.2", "v1.2.3", "v1.2.4", "v1.3.0", "v1.4.0", "v1.4.1", "v1.4.2",
			"v1.4.3", "v1.4.4",
		},
		steps: map[Step]int{StepV0: 5, StepMinor: 4, StepPatch: 8},
	},
	{
		// No tags at all: the proxy list is empty and Kubernetes pins a
		// pseudo-version (see TestRealPseudoVersions).
		path:  "github.com/armon/circbuf",
		want:  nil,
		steps: map[Step]int{},
	},
}

func readProxyFile(t *testing.T, path, file string) []byte {
	t.Helper()
	esc, err := module.EscapePath(path)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join("testdata", "proxy", filepath.FromSlash(esc), "@v", file))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func realReleases(t *testing.T, c realCase) ([]string, []Retraction, []string) {
	t.Helper()
	list := strings.Fields(string(readProxyFile(t, c.path, "list")))
	var retracted []Retraction
	if c.mod != "" {
		// The go command reads retractions from the highest release, so
		// the fixture's go.mod must be exactly that one.
		all := Releases(c.path, list, nil)
		if latest := all[len(all)-1]; latest != c.mod {
			t.Fatalf("highest release is %s, fixture go.mod is %s", latest, c.mod)
		}
		var err error
		retracted, err = ParseRetractions(readProxyFile(t, c.path, c.mod+".mod"))
		if err != nil {
			t.Fatal(err)
		}
	}
	return list, retracted, Releases(c.path, list, retracted)
}

func TestRealReleaseLists(t *testing.T) {
	for _, c := range realCases {
		t.Run(c.path, func(t *testing.T) {
			_, _, got := realReleases(t, c)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("Releases:\n got %v\nwant %v", got, c.want)
			}
			steps := map[Step]int{}
			for _, p := range Pairs(c.path, got) {
				steps[p.Step]++
			}
			if !reflect.DeepEqual(steps, c.steps) {
				t.Errorf("steps = %v, want %v", steps, c.steps)
			}
		})
	}
}

// Without its retractions prometheus/common would look like a v1 module with
// 34 promised steps (20 minor, 14 patch, counted by hand from the list); the retractions are what keep it out of the v1+ rows.
func TestRealRetractionsChangeTheDenominator(t *testing.T) {
	c := realCases[0]
	list, retracted, kept := realReleases(t, c)
	// 37 retract entries for 36 distinct versions: v1.20.3 is listed twice.
	if len(retracted) != 37 {
		t.Fatalf("parsed %d retract entries, want 37", len(retracted))
	}
	all := Releases(c.path, list, nil)
	if len(all) != 133 || len(all)-len(kept) != 36 {
		t.Fatalf("%d releases before retractions, %d after", len(all), len(kept))
	}
	steps := map[Step]int{}
	for _, p := range Pairs(c.path, all) {
		steps[p.Step]++
	}
	want := map[Step]int{StepV0: 98, StepMinor: 20, StepPatch: 14}
	if !reflect.DeepEqual(steps, want) {
		t.Errorf("steps ignoring retractions = %v, want %v", steps, want)
	}
}

// Pseudo-versions never appear in proxy lists, but Kubernetes v1.31.0 pins
// them in its go.mod (lines quoted from that file). They are not releases,
// and any step touching one is labelled prerelease.
func TestRealPseudoVersions(t *testing.T) {
	pins := []struct{ path, v string }{
		{"github.com/armon/circbuf", "v0.0.0-20150827004946-bbbad097214e"},
		{"github.com/golang/groupcache", "v0.0.0-20210331224755-41bb18bfe9da"},
		// a pseudo-version that is also +incompatible (an indirect pin)
		{"github.com/mistifyio/go-zfs", "v2.1.2-0.20190413222219-f784269be439+incompatible"},
	}
	for _, p := range pins {
		if !module.IsPseudoVersion(p.v) || !IsPrerelease(p.v) {
			t.Errorf("%s not seen as a pseudo-version", p.v)
		}
		if got := Releases(p.path, []string{p.v}, nil); got != nil {
			t.Errorf("Releases(%s) kept %v", p.v, got)
		}
	}
	// A module that has tags and a pinned pseudo-version in between.
	if got := ClassifyIn("github.com/golang/groupcache", "v0.0.0-20210331224755-41bb18bfe9da", "v0.1.0"); got != StepPrerelease {
		t.Errorf("pseudo -> tag = %s", got)
	}
	if got := ClassifyIn("github.com/mistifyio/go-zfs", "v2.1.1+incompatible", "v2.1.2-0.20190413222219-f784269be439+incompatible"); got != StepInvalid {
		t.Errorf("+incompatible pseudo step = %s", got)
	}
}

// The committed sample must hold the same lists, so the study's
// denominator is the one checked by hand above.
func TestRealListsMatchCommittedSample(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "data", "sample", "releases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ms []struct {
		Module   string
		Releases []struct{ Version string }
		Pairs    []Pair
	}
	if err := json.Unmarshal(b, &ms); err != nil {
		t.Fatal(err)
	}
	for _, c := range realCases {
		found := false
		for _, m := range ms {
			if m.Module != c.path {
				continue
			}
			found = true
			var got []string
			for _, r := range m.Releases {
				got = append(got, r.Version)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("%s in data/sample: %v", c.path, got)
			}
			if want := Pairs(c.path, c.want); len(m.Pairs)+len(want) > 0 && !reflect.DeepEqual(m.Pairs, want) {
				t.Errorf("%s pairs in data/sample differ", c.path)
			}
		}
		if !found {
			t.Errorf("%s missing from data/sample", c.path)
		}
	}
}
