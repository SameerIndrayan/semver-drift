package usage

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// Text prints one line per reference and a count at the end
func Text(w io.Writer, res *Result) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for _, r := range res.Refs {
		mod := r.Module
		if r.Version != "" {
			mod += "@" + r.Version
		}
		var notes []string
		if r.Alias != "" {
			notes = append(notes, "written as "+r.Alias)
		}
		if len(r.TypeArgs) > 0 {
			notes = append(notes, "["+strings.Join(r.TypeArgs, ", ")+"]")
		}
		if len(r.Promoted) > 0 {
			notes = append(notes, "promoted via "+strings.Join(r.Promoted, "."))
		}
		if r.Form != "" {
			notes = append(notes, r.Form)
		}
		line := fmt.Sprintf("%s:%d:%d\t%s\t%s.%s\t%s", r.File, r.Line, r.Col, mod, last(r.Package), r.Symbol, r.Kind)
		if len(notes) > 0 {
			line += "\t" + strings.Join(notes, "; ") // no trailing blanks when there are no notes
		}
		fmt.Fprintln(tw, line)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	syms, mods := Counts(res)
	_, err := fmt.Fprintf(w, "%d references to %d symbols of %d %s\n", len(res.Refs), syms, mods, plural(mods, "module"))
	for _, e := range res.Errors {
		fmt.Fprintf(w, "error: %s\n", e) // refs may be missing for these packages
	}
	return err
}

// Counts gives the number of distinct symbols and modules referenced
func Counts(res *Result) (symbols, modules int) {
	s, m := map[string]bool{}, map[string]bool{}
	for _, r := range res.Refs {
		s[r.Package+"."+r.Symbol] = true
		m[r.Module] = true
	}
	return len(s), len(m)
}

func last(pkg string) string {
	return pkg[strings.LastIndex(pkg, "/")+1:] // example.com/kit/clock -> clock
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
