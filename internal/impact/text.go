package impact

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
)

// Text prints the header, one line per hit and the changes nothing uses
func Text(w io.Writer, r *Report) error {
	fmt.Fprintf(w, "%s %s -> %s (%s step) in %s\n", r.Module, r.From, r.To, r.Step, r.Project)
	if r.Replace != "" {
		fmt.Fprintf(w, "note: go.mod replaces %s with %s, the diff compares the proxy releases\n", r.Module, r.Replace)
	}
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	for _, h := range r.Hits {
		line := fmt.Sprintf("%s:%d:%d\t%s\t%s", h.File, h.Line, h.Col, name(h.Change), h.Change.Kind)
		var extra []string
		if h.Change.Message != string(h.Change.Kind) {
			extra = append(extra, h.Change.Message) // "removed: removed" says nothing new
		}
		if n := note(h); n != "" {
			extra = append(extra, n)
		}
		if len(extra) > 0 {
			line += "\t" + strings.Join(extra, "; ")
		}
		fmt.Fprintln(tw, line)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(w, "%d %s in your code hit %d of %d incompatible %s (%d references to the module)\n",
		len(r.Hits), plural(len(r.Hits), "place"), r.Symbols(), r.Breaking, plural(r.Breaking, "change"), r.Refs)
	if len(r.Unused) > 0 {
		var names []string
		for _, c := range r.Unused {
			names = append(names, name(c))
		}
		fmt.Fprintf(w, "not used here: %s\n", strings.Join(names, ", "))
	}
	for _, e := range r.Errors {
		fmt.Fprintf(w, "error: %s\n", e)
	}
	verdict := "OK: no symbol you use changes incompatibly"
	switch {
	case r.Affected():
		verdict = "BREAKS: the upgrade changes symbols you use"
	case r.Status == drift.StatusUnknown || len(r.Errors) > 0:
		verdict = "UNKNOWN: see the errors above"
	}
	_, err := fmt.Fprintln(w, verdict)
	return err
}

// note says how the line reaches the changed symbol when it is not plain
func note(h Hit) string {
	var n []string
	switch h.Match {
	case MatchType:
		n = append(n, "uses "+h.Symbol+" of the changed type")
	case MatchPackage:
		n = append(n, "package removed")
	case MatchInterface:
		n = append(n, "breaks only if your types implement "+h.Symbol)
	}
	if len(h.Promoted) > 0 {
		n = append(n, "promoted via "+strings.Join(h.Promoted, "."))
	}
	if h.Form != "" {
		n = append(n, h.Form)
	}
	if h.Alias != "" {
		n = append(n, "written as "+h.Alias)
	}
	return strings.Join(n, "; ")
}

// name gives pkg.Symbol with the last package element, like usage prints it
func name(c drift.Change) string {
	pkg := c.Package[strings.LastIndex(c.Package, "/")+1:]
	if c.Symbol == "" {
		return c.Package
	}
	return pkg + "." + c.Symbol
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
