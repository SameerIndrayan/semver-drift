package report

import (
	"fmt"
	"io"
	"strings"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/history"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

// MaxListed is how many incompatible changes Timeline prints under one
// breaking pair before it says how many more there are. The JSON output
// always has all of them.
const MaxListed = 5

// stepOrder fixes the order of the per-step lines in the summary.
var stepOrder = []versions.Step{versions.StepPatch, versions.StepMinor, versions.StepMajor,
	versions.StepV0, versions.StepPrerelease, versions.StepInvalid}

// Timeline writes a module's release history as a vertical timeline: each
// release with its publication date, and between two releases the step and
// verdict of that pair, the incompatible changes of a breaking pair and the
// first error of an unknown one. A summary by step follows.
func Timeline(w io.Writer, t *history.Timeline) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d %s, %d %s", t.Module, len(t.Releases), plural(len(t.Releases), "release", "releases"),
		len(t.Pairs), plural(len(t.Pairs), "pair", "pairs"))
	if t.License != "" {
		fmt.Fprintf(&b, ", licence %s", t.License)
	}
	b.WriteString("\n\n")
	for i, rel := range t.Releases {
		fmt.Fprintf(&b, "  %s", rel.Version)
		if len(rel.Published) >= 10 {
			fmt.Fprintf(&b, "  %s", rel.Published[:10])
		}
		b.WriteString("\n")
		if i < len(t.Pairs) {
			pairLines(&b, t.Module, t.Pairs[i])
		}
	}
	s := t.Summary
	fmt.Fprintf(&b, "\n%d %s: %d compatible, %d breaking, %d unknown; %d semver %s\n",
		s.Pairs, plural(s.Pairs, "pair", "pairs"), s.Compatible, s.Breaking, s.Unknown, s.Violations, plural(s.Violations, "violation", "violations"))
	for _, st := range stepOrder {
		if c := s.Steps[st]; c != nil {
			fmt.Fprintf(&b, "  %-6s %d %s: %d compatible, %d breaking, %d unknown\n",
				st, c.Pairs, plural(c.Pairs, "pair", "pairs"), c.Compatible, c.Breaking, c.Unknown)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func pairLines(b *strings.Builder, module string, p history.Pair) {
	fmt.Fprintf(b, "    |  %-6s %s", p.Step, verdict(p.Status))
	switch p.Status {
	case drift.StatusBreaking:
		fmt.Fprintf(b, "  %d incompatible, %d compatible %s", p.Incompatible, p.Compatible, plural(p.Compatible, "change", "changes"))
		if p.Violation {
			b.WriteString("  <- semver violation")
		}
	case drift.StatusCompatible:
		if p.Compatible > 0 {
			fmt.Fprintf(b, "  %d compatible %s", p.Compatible, plural(p.Compatible, "change", "changes"))
		}
	}
	b.WriteString("\n")
	listed := 0
	for _, c := range p.Changes {
		if !c.Breaking {
			continue
		}
		if listed == MaxListed {
			fmt.Fprintf(b, "    |    ... and %d more\n", p.Incompatible-MaxListed)
			break
		}
		fmt.Fprintf(b, "    |    - %s: %s\n", qualified(module, c), c.Message)
		listed++
	}
	if p.Status == drift.StatusUnknown && len(p.Errors) > 0 {
		e := trimSourcePaths(p.Errors[0], module)
		if i := strings.IndexByte(e, '\n'); i >= 0 {
			e = e[:i]
		}
		if len(e) > 120 {
			e = e[:117] + "..."
		}
		fmt.Fprintf(b, "    |    error: %s\n", e)
	}
}

// trimSourcePaths shortens file names in an error to their place inside the
// module, so ".../src/example.com/m@v1.0.0/sub/x.go:7:2: undefined: y"
// becomes "sub/x.go:7:2: undefined: y". The cache directory says nothing
// about the error and would push the message out of the line.
func trimSourcePaths(e, module string) string {
	marker := "/" + module + "@"
	for {
		i := strings.Index(e, marker)
		if i < 0 {
			return e
		}
		start := strings.LastIndexAny(e[:i], " \t\n") + 1
		end := strings.IndexByte(e[i+len(marker):], '/')
		if end < 0 {
			return e
		}
		e = e[:start] + e[i+len(marker)+end+1:]
	}
}

func verdict(s drift.Status) string {
	if s == drift.StatusCompatible {
		return string(s)
	}
	return strings.ToUpper(string(s))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
