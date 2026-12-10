package agree

import (
	"fmt"
	"io"
	"strings"
)

// Markdown writes the 2x2 table, the agreement figures and every disagreement.
func Markdown(w io.Writer, r *Result) error {
	var b strings.Builder
	fmt.Fprintf(&b, "Labelled pairs: %d; compared: %d", r.Labelled, r.Compared)
	if len(r.Skipped) > 0 {
		fmt.Fprintf(&b, "; skipped: %d (listed below)", len(r.Skipped))
	}
	b.WriteString(".\n\n")

	b.WriteString("| tool says | label breaking | label compatible | total |\n")
	b.WriteString("|---|---:|---:|---:|\n")
	fmt.Fprintf(&b, "| breaking | %d | %d | %d |\n", r.BothBreaking, r.OverWarn, r.BothBreaking+r.OverWarn)
	fmt.Fprintf(&b, "| compatible | %d | %d | %d |\n", r.Missed, r.BothCompatible, r.Missed+r.BothCompatible)
	fmt.Fprintf(&b, "| total | %d | %d | %d |\n\n", r.BothBreaking+r.Missed, r.OverWarn+r.BothCompatible, r.Compared)

	fmt.Fprintf(&b, "- Agreement: %s.\n", rateText(r.Agreement))
	fmt.Fprintf(&b, "- Cohen's kappa: %.2f.\n", r.Kappa)
	fmt.Fprintf(&b, "- Pairs the tool calls breaking that break callers by hand label: %s.\n", rateText(r.FlaggedBreak))
	fmt.Fprintf(&b, "- Pairs the tool calls compatible that are compatible by hand label: %s.\n", rateText(r.ClearedCompat))

	fmt.Fprintf(&b, "\nDisagreements (%d):\n\n", len(r.Disagreements))
	if len(r.Disagreements) > 0 {
		b.WriteString("| module | pair | step | tool | label | note |\n")
		b.WriteString("|---|---|---|---|---|---|\n")
		for _, p := range r.Disagreements {
			tool := string(p.Tool)
			if p.Incompatible > 0 {
				tool = fmt.Sprintf("%s (%d)", tool, p.Incompatible) // number of incompatible changes apidiff listed
			}
			fmt.Fprintf(&b, "| %s | %s..%s | %s | %s | %s | %s |\n", p.Module, p.Old, p.New, p.Step, tool, p.Label.Label, cell(p.Note))
		}
	}
	if len(r.Skipped) > 0 {
		fmt.Fprintf(&b, "\nSkipped (%d):\n\n", len(r.Skipped))
		for _, p := range r.Skipped {
			why := "tool verdict " + string(p.Tool)
			if p.Missing {
				why = "not in the study"
			}
			fmt.Fprintf(&b, "- %s %s..%s: %s\n", p.Module, p.Old, p.New, why)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func rateText(r Rate) string {
	if r.N == 0 {
		return "n/a (no pairs)"
	}
	return fmt.Sprintf("%d of %d, %.1f%% (95%% CI %.1f%%-%.1f%%)", r.K, r.N, 100*r.Rate, 100*r.Low, 100*r.High)
}

// cell keeps a note inside one markdown table cell
func cell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	return strings.ReplaceAll(s, "\n", " ")
}
