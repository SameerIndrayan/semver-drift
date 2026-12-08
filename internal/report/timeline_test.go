package report

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/history"
	sampledata "github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

func TestTimelineText(t *testing.T) {
	var removed []drift.Change
	for i := 1; i <= 7; i++ {
		removed = append(removed, drift.Change{Package: "example.com/m/sub", Symbol: fmt.Sprintf("F%d", i),
			Kind: drift.KindRemoved, Breaking: true, Message: "removed"})
	}
	tl := &history.Timeline{
		Module:  "example.com/m",
		License: "MIT",
		Releases: []sampledata.Release{
			{Version: "v0.9.0", Published: "2023-11-02T10:00:00Z"},
			{Version: "v1.0.0", Published: "2024-01-10T09:00:00Z"},
			{Version: "v1.0.1"},
			{Version: "v1.1.0", Published: "2024-03-30T09:00:00Z"},
		},
		Pairs: []history.Pair{
			{Old: "v0.9.0", New: "v1.0.0", Step: versions.StepV0, Status: drift.StatusCompatible, Compatible: 2,
				Changes: []drift.Change{{Package: "example.com/m", Symbol: "G", Kind: drift.KindAdded, Message: "added"}}},
			{Old: "v1.0.0", New: "v1.0.1", Step: versions.StepPatch, Status: drift.StatusUnknown,
				Errors: []string{"v1.0.1: " + strings.Repeat("x", 130) + "\nsecond line"}},
			{Old: "v1.0.1", New: "v1.1.0", Step: versions.StepMinor, Status: drift.StatusBreaking, Violation: true,
				Incompatible: 7, Compatible: 0, Changes: removed},
		},
		Summary: history.Summary{
			Releases: 4, Violations: 1,
			Tally: history.Tally{Pairs: 3, Compatible: 1, Breaking: 1, Unknown: 1},
			Steps: map[versions.Step]*history.Tally{
				versions.StepV0:    {Pairs: 1, Compatible: 1},
				versions.StepPatch: {Pairs: 1, Unknown: 1},
				versions.StepMinor: {Pairs: 1, Breaking: 1},
			},
		},
	}
	// The error line is cut to 120 characters: "v1.0.1: " (8) + 109 x + "...".
	var b bytes.Buffer
	if err := Timeline(&b, tl); err != nil {
		t.Fatal(err)
	}
	want := `example.com/m: 4 releases, 3 pairs, licence MIT

  v0.9.0  2023-11-02
    |  v0     compatible  2 compatible changes
  v1.0.0  2024-01-10
    |  patch  UNKNOWN
    |    error: v1.0.1: ` + strings.Repeat("x", 109) + `...
  v1.0.1
    |  minor  BREAKING  7 incompatible, 0 compatible changes  <- semver violation
    |    - sub.F1: removed
    |    - sub.F2: removed
    |    - sub.F3: removed
    |    - sub.F4: removed
    |    - sub.F5: removed
    |    ... and 2 more
  v1.1.0  2024-03-30

3 pairs: 1 compatible, 1 breaking, 1 unknown; 1 semver violation
  patch  1 pair: 0 compatible, 0 breaking, 1 unknown
  minor  1 pair: 0 compatible, 1 breaking, 0 unknown
  v0     1 pair: 1 compatible, 0 breaking, 0 unknown
`
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestTrimSourcePaths(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"v1.0.0: /tmp/c/src/example.com/m@v1.0.0/sub/x.go:7:2: undefined: y",
			"v1.0.0: sub/x.go:7:2: undefined: y"},
		{"/a/example.com/m@v1.0.0/x.go:1:1: a; /a/example.com/m@v1.0.0/y.go:2:2: b",
			"x.go:1:1: a; y.go:2:2: b"},
		// Another module's path and a message without paths stay as they are.
		{"/a/example.com/other@v1.0.0/x.go:1:1: a", "/a/example.com/other@v1.0.0/x.go:1:1: a"},
		{"zip example.com/m@v1.0.1: not found", "zip example.com/m@v1.0.1: not found"},
	} {
		if got := trimSourcePaths(c.in, "example.com/m"); got != c.want {
			t.Errorf("trimSourcePaths(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
