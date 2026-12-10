package eval

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// Output is everything one run writes to eval.json
type Output struct {
	Consumers  string   `json:"consumers"`  // the pinned consumer file
	Candidates int      `json:"candidates"` // newest releases tried per dependency
	Go         string   `json:"go"`         // local go version
	Date       string   `json:"date"`       // utc day of the run
	Summary    Summary  `json:"summary"`
	Results    []Result `json:"results"`
}

// Markdown writes precision and recall, the 2x2 tables and every wrong case
func Markdown(w io.Writer, o *Output) error {
	s := o.Summary
	var b strings.Builder
	fmt.Fprintf(&b, "Upgrades: %d (go %s, newest of %d releases go get could apply); measured %d in %d consumers.\n",
		s.Upgrades, o.Go, o.Candidates, s.Measured, s.Consumers)
	b.WriteString("Not measured: " + statusList(s.ByStatus) + ".\n")
	for _, k := range sortedKeys(s.Reasons) {
		fmt.Fprintf(&b, "- %s: %d\n", k, s.Reasons[k])
	}

	l := s.Lines
	b.WriteString("\nLines (the consumer's own code; reported by impact against a compiler error after the upgrade):\n\n")
	b.WriteString("| | compiler error | compiles |\n|---|---:|---:|\n")
	fmt.Fprintf(&b, "| reported | %d | %d |\n| not reported | %d | - |\n", l.TP, l.FP, l.FN)
	fmt.Fprintf(&b, "\n- Precision: %s\n- Recall: %s\n", rateText(l.Precision), rateText(l.Recall))
	if s.Stopped > 0 {
		fmt.Fprintf(&b, "\nLeft out of the line counts: %d upgrades whose build stopped at an import it could not resolve, before any type checking (%d reported lines in them were never compiled). They count in the upgrade table.\n", s.Stopped, s.StoppedPredicted)
	}

	b.WriteString("\nUpgrades (impact reports at least one line, against go build failing):\n\n")
	b.WriteString("| prediction | build fails anywhere | builds | own code fails | own code builds |\n|---|---:|---:|---:|---:|\n")
	fmt.Fprintf(&b, "| impact warns | %d | %d | %d | %d |\n", s.Build.TP, s.Build.FP, s.OwnCode.TP, s.OwnCode.FP)
	fmt.Fprintf(&b, "| impact silent | %d | %d | %d | %d |\n", s.Build.FN, s.Build.TN, s.OwnCode.FN, s.OwnCode.TN)
	fmt.Fprintf(&b, "| raw diff warns | %d | %d | | |\n", s.RawBuild.TP, s.RawBuild.FP)
	fmt.Fprintf(&b, "| raw diff silent | %d | %d | | |\n", s.RawBuild.FN, s.RawBuild.TN)
	fmt.Fprintf(&b, "\n- impact, build fails anywhere: precision %s, recall %s\n", rateText(s.Build.Precision), rateText(s.Build.Recall))
	fmt.Fprintf(&b, "- impact, own code fails: precision %s, recall %s\n", rateText(s.OwnCode.Precision), rateText(s.OwnCode.Recall))
	fmt.Fprintf(&b, "- raw diff, build fails anywhere: precision %s, recall %s\n", rateText(s.RawBuild.Precision), rateText(s.RawBuild.Recall))

	var rows []Result
	for _, r := range o.Results {
		if r.Status == StatusMeasured && (r.Raw() > 0 || r.Failed()) {
			rows = append(rows, r)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ID() < rows[j].ID() })
	if len(rows) > 0 {
		b.WriteString("\nMeasured upgrades with a raw warning or a failed build:\n\n")
		b.WriteString("| consumer | upgrade | raw | matched | reported lines | error lines | tp | fp | fn | errors elsewhere |\n")
		b.WriteString("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")
		for _, r := range rows {
			matched := 0
			for _, d := range r.Diffs {
				matched += d.Matched
			}
			fmt.Fprintf(&b, "| %s %s | %s %s..%s | %d | %d | %d | %d | %d | %d | %d | %d |\n",
				r.Consumer, r.Version, r.Module, r.Selected, r.To, r.Raw(), matched, len(r.Predicted), r.ErrLines, len(r.TP), len(r.FP), len(r.FN), r.Outside)
		}
	}

	b.WriteString("\nWrong upgrades (impact warned and the build passed, or it was silent and the build failed):\n\n")
	wrong := 0
	for _, r := range rows {
		switch {
		case r.Warned() && !r.Failed():
			fmt.Fprintf(&b, "- warned, builds: %s %s, %s %s..%s, %d lines reported\n", r.Consumer, r.Version, r.Module, r.Selected, r.To, len(r.Predicted))
			wrong++
		case !r.Warned() && r.Failed():
			fmt.Fprintf(&b, "- silent, fails: %s %s, %s %s..%s, %d own error lines, %d errors in other modules\n", r.Consumer, r.Version, r.Module, r.Selected, r.To, r.ErrLines, r.Outside)
			wrong++
		}
	}
	if wrong == 0 {
		b.WriteString("- none\n")
	}

	var fps, fns, tps, stopped []string
	for _, r := range rows {
		if r.Stopped {
			for _, e := range r.Errors {
				if LoadError(e.Msg) && !e.Outside {
					stopped = append(stopped, fmt.Sprintf("- %s %s, %s..%s: `%s:%d:%d` %s (%d lines reported in this upgrade, none compiled)", r.Consumer, r.Version, r.Module, r.To, e.File, e.Line, e.Col, oneLine(e.Msg), len(r.Predicted)))
				}
			}
			continue // its lines are not scored
		}
		for _, l := range r.TP {
			tps = append(tps, fmt.Sprintf("- %s %s, %s..%s: `%s:%d` %s", r.Consumer, r.Version, r.Module, r.To, l.File, l.Line, oneLine(strings.Join(l.Symbols, "; "))))
		}
		for _, l := range r.FP {
			fps = append(fps, fmt.Sprintf("- %s %s, %s..%s: `%s:%d` %s", r.Consumer, r.Version, r.Module, r.To, l.File, l.Line, oneLine(strings.Join(l.Symbols, "; "))))
		}
		for _, e := range r.FN {
			fns = append(fns, fmt.Sprintf("- %s %s, %s..%s: `%s:%d:%d` %s", r.Consumer, r.Version, r.Module, r.To, e.File, e.Line, e.Col, oneLine(e.Msg)))
		}
	}
	section := func(title string, xs []string) {
		b.WriteString("\n" + title + ":\n\n")
		if len(xs) == 0 {
			b.WriteString("- none\n")
			return
		}
		b.WriteString(strings.Join(xs, "\n") + "\n")
	}
	if len(stopped) > 0 {
		section("Builds that stopped at an import (not scored per line)", stopped)
	}
	section("Reported lines that broke (true positives)", tps)
	section("Reported lines that still compile (false positives)", fps)
	section("Error lines in the consumer's code nothing reported (false negatives)", fns)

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
		section("Error lines in other modules of the build (impact only reads the consumer's code)", elsewhere)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func rateText(r Rate) string {
	if r.N == 0 {
		return "n/a (0 of 0)"
	}
	return fmt.Sprintf("%d of %d, %.1f%% (95%% CI %.1f%%-%.1f%%)", r.K, r.N, 100*r.Rate, 100*r.Low, 100*r.High)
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
	var parts []string
	for _, k := range sortedKeys(m) {
		if k != StatusMeasured {
			parts = append(parts, fmt.Sprintf("%s %d", k, m[k]))
		}
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, ", ")
}

func oneLine(s string) string {
	if len(s) > 160 {
		s = s[:157] + "..." // long type names make the list unreadable
	}
	return strings.ReplaceAll(s, "|", "\\|")
}
