// Package report renders drift reports for people (text) and programs (JSON).
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
)

// Text writes a short human-readable report.
func Text(w io.Writer, r *drift.Report) error {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s -> %s (%s step): %s\n", r.Module, r.Old, r.New, r.Step, strings.ToUpper(string(r.Status)))
	if r.Violation() {
		fmt.Fprintf(&b, "  semver promise broken: a %s release must not remove or change exported API\n", r.Step)
	}
	for _, e := range r.Errors {
		fmt.Fprintf(&b, "  error: %s\n", e)
	}
	section := func(title string, breaking bool) {
		var lines []string
		for _, c := range r.Changes {
			if c.Breaking == breaking {
				lines = append(lines, fmt.Sprintf("  - %s: %s", qualified(r.Module, c), c.Message))
			}
		}
		if len(lines) > 0 {
			fmt.Fprintf(&b, "%s (%d):\n%s\n", title, len(lines), strings.Join(lines, "\n"))
		}
	}
	section("Incompatible", true)
	section("Compatible", false)
	_, err := io.WriteString(w, b.String())
	return err
}

// qualified names a symbol relative to the module root, e.g. "units.Pi".
func qualified(module string, c drift.Change) string {
	pkg := strings.TrimPrefix(strings.TrimPrefix(c.Package, module), "/")
	switch {
	case pkg == "":
		return c.Symbol
	case c.Symbol == "":
		return pkg
	default:
		return pkg + "." + c.Symbol
	}
}

// JSON writes the report as indented JSON.
func JSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
