package warnings

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// Output is everything one run writes to warnings.json
type Output struct {
	Sample  string   `json:"sample"` // the sample file the consumers come from
	Steps   int      `json:"steps"`  // release steps per consumer
	Go      string   `json:"go"`     // local go version, the newest go directive that can be built
	Date    string   `json:"date"`   // utc day of the run
	Summary Summary  `json:"summary"`
	Results []Result `json:"results"`
	Skips   []Skip   `json:"skips"`
}

// Markdown writes the summary tables, every case that had something to say, and every missed error line
func Markdown(w io.Writer, o *Output) error {
	s := o.Summary
	var b strings.Builder
	fmt.Fprintf(&b, "Upgrades: %d from %d consumer release steps (newest %d per consumer, go %s); measured %d in %d consumers.\n",
		s.Cases, steps(o.Results), o.Steps, o.Go, s.Measured, s.Consumers)
	b.WriteString("Not measured: " + statusList(s.ByStatus) + ".\n")
	for _, k := range sortedKeys(s.Reasons) {
		fmt.Fprintf(&b, "- %s: %d\n", k, s.Reasons[k])
	}
	b.WriteString("\n")

	b.WriteString("| warnings | raw diff | usage matched |\n|---|---:|---:|\n")
	fmt.Fprintf(&b, "| incompatible changes reported | %d | %d |\n", s.RawChanges, s.MatchedChanges)
	fmt.Fprintf(&b, "| upgrades with a warning | %d | %d |\n", s.RawWarned, s.MatchWarned)
	fmt.Fprintf(&b, "\nReduction in reported changes: %s (1 - %d/%d).\n\n", pct(s.Reduction), s.MatchedChanges, s.RawChanges)

	b.WriteString("| real breaks (go build after the upgrade) | count |\n|---|---:|\n")
	fmt.Fprintf(&b, "| upgrades whose own code stopped compiling | %d |\n", s.Broke)
	fmt.Fprintf(&b, "| of those, warned by usage matching | %d |\n", s.BrokeCaught)
	fmt.Fprintf(&b, "| of those, missed by usage matching | %d |\n", s.BrokeMissed)
	fmt.Fprintf(&b, "| of those, warned by the raw diff | %d |\n", s.BrokeRaw)
	fmt.Fprintf(&b, "| upgrades that failed only inside another module | %d |\n", s.OnlyOutside)
	fmt.Fprintf(&b, "| upgrades whose build failed anywhere | %d |\n", s.Failed)
	fmt.Fprintf(&b, "| of those, missed by usage matching | %d |\n", s.FailedMissed)
	fmt.Fprintf(&b, "| upgrades warned by usage matching that still compiled | %d |\n", s.FlaggedNoBreak)
	fmt.Fprintf(&b, "| error lines in the consumers' code | %d |\n", s.ErrLines)
	fmt.Fprintf(&b, "| of those, on a line usage matching reported | %d |\n", s.PredictedLines)
	fmt.Fprintf(&b, "| of those, missed | %d |\n", s.MissedLines)

	var rows []Result
	for _, r := range o.Results {
		if r.Status == StatusMeasured && (r.Raw > 0 || r.Broke() || r.Outside > 0) {
			rows = append(rows, r)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ID() < rows[j].ID() })
	if len(rows) > 0 {
		b.WriteString("\nMeasured upgrades with a raw warning or a failed build:\n\n")
		b.WriteString("| consumer | dependency | step | raw | matched | hit lines | error lines | missed lines | errors elsewhere |\n")
		b.WriteString("|---|---|---|---:|---:|---:|---:|---:|---:|\n")
		for _, r := range rows {
			fmt.Fprintf(&b, "| %s %s | %s %s..%s | %s | %d | %d | %d | %d | %d | %d |\n",
				r.Consumer, r.Version, r.Module, r.Selected, r.To, r.Step, r.Raw, r.Matched, r.HitLines, r.ErrLines, len(r.Missed), r.Outside)
		}
	}
	var missed []string
	for _, r := range rows {
		for _, e := range r.Missed {
			missed = append(missed, fmt.Sprintf("- %s %s, %s..%s: `%s:%d:%d` %s", r.Consumer, r.Version, r.Module, r.To, e.File, e.Line, e.Col, oneLine(e.Msg)))
		}
	}
	if len(missed) > 0 {
		b.WriteString("\nError lines usage matching did not report:\n\n" + strings.Join(missed, "\n") + "\n")
	}
	var elsewhere []string
	for _, r := range rows {
		seen := map[string]bool{}
		for _, e := range r.Errors {
			k := fmt.Sprintf("%s:%d", e.File, e.Line)
			if !e.Outside || seen[k] {
				continue
			}
			seen[k] = true
			elsewhere = append(elsewhere, fmt.Sprintf("- %s %s, %s..%s: `%s:%d:%d` %s", r.Consumer, r.Version, r.Module, r.To, e.File, e.Line, e.Col, oneLine(e.Msg)))
		}
	}
	if len(elsewhere) > 0 {
		b.WriteString("\nError lines in other modules of the build (usage of the consumer cannot see these):\n\n" + strings.Join(elsewhere, "\n") + "\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// steps counts the distinct consumer release steps the cases come from
func steps(rs []Result) int {
	seen := map[string]bool{}
	for _, r := range rs {
		seen[r.Consumer+"@"+r.Version] = true
	}
	return len(seen)
}

// sortedKeys orders by count, largest first, then by name
func sortedKeys(m map[string]int) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}

func statusList(m map[string]int) string {
	var keys []string
	for k := range m {
		if k != StatusMeasured {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return "none"
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	var parts []string
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s %d", k, m[k]))
	}
	return strings.Join(parts, ", ")
}

func pct(f float64) string { return fmt.Sprintf("%.1f%%", 100*f) }

func oneLine(s string) string {
	if len(s) > 160 {
		s = s[:157] + "..." // long type names make the list unreadable
	}
	return strings.ReplaceAll(s, "|", "\\|")
}
