package study

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// rowNames are the table's first column for each Row.Label.
var rowNames = map[string]string{
	"patch":       "v1+ patch",
	"minor":       "v1+ minor",
	"patch+minor": "v1+ patch and minor",
	"v0":          "v0 (no promise)",
}

// Markdown writes the findings table, the unknown pairs by reason, what was
// skipped, and the modules with the most breaking promised pairs.
func Markdown(w io.Writer, r *Result) error {
	var b strings.Builder
	b.WriteString("| pairs | modules | pairs analysed | compatible | breaking | unknown | breaking share (95% CI) | if unknowns were compatible / breaking | modules with a breaking pair |\n")
	b.WriteString("|---|---:|---:|---:|---:|---:|---:|---:|---:|\n")
	for _, row := range r.Rows {
		share := "n/a"
		if row.Compatible+row.Breaking > 0 {
			share = fmt.Sprintf("%s (%s-%s)", pct(row.Share), pct(row.CILow), pct(row.CIHigh))
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %d | %s | %s / %s | %d |\n",
			rowNames[row.Label], row.Modules, row.Pairs, row.Compatible, row.Breaking, row.Unknown,
			share, pct(row.Floor), pct(row.Ceiling), row.ModulesBreaking)
	}

	unknown := 0
	reasons := make([]string, 0, len(r.UnknownReasons))
	for k, n := range r.UnknownReasons {
		unknown += n
		reasons = append(reasons, k)
	}
	sort.Slice(reasons, func(i, j int) bool {
		a, c := r.UnknownReasons[reasons[i]], r.UnknownReasons[reasons[j]]
		if a != c {
			return a > c
		}
		return reasons[i] < reasons[j]
	})
	fmt.Fprintf(&b, "\nUnknown pairs: %d", unknown)
	for i, k := range reasons {
		sep := ", "
		if i == 0 {
			sep = " ("
		}
		fmt.Fprintf(&b, "%s%s %d", sep, k, r.UnknownReasons[k])
	}
	if len(reasons) > 0 {
		b.WriteString(")")
	}
	b.WriteString(".\n")

	mods, pairs := 0, 0
	why := map[string]int{}
	for _, s := range r.Skipped {
		if s.Pair == "" {
			mods++
			if strings.HasPrefix(s.Why, "release list") {
				why["release list error"]++
			} else {
				why[s.Why]++
			}
		} else {
			pairs++
		}
	}
	fmt.Fprintf(&b, "Sample: %d modules; %d with at least one studied pair; %d skipped", r.SampleModules, len(r.Modules), mods)
	keys := make([]string, 0, len(why))
	for k := range why {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		sep := ", "
		if i == 0 {
			sep = " ("
		}
		fmt.Fprintf(&b, "%s%s %d", sep, k, why[k])
	}
	if len(keys) > 0 {
		b.WriteString(")")
	}
	fmt.Fprintf(&b, "; %d pairs of other steps skipped.\n", pairs)

	if top := TopBreaking(r.Modules, 10); len(top) > 0 {
		b.WriteString("\nModules with the most breaking v1+ patch and minor pairs:\n\n")
		b.WriteString("| module | patch and minor pairs | breaking | unknown |\n|---|---:|---:|---:|\n")
		for _, t := range top {
			fmt.Fprintf(&b, "| %s | %d | %d | %d |\n", t.Label, t.Pairs, t.Breaking, t.Unknown)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// pct formats a share as a percentage with one decimal.
func pct(f float64) string { return fmt.Sprintf("%.1f%%", 100*f) }
