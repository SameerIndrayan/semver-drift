// Package impact intersects the dependency symbols a project uses with the changes of a proposed upgrade
package impact

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/usage"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
	"golang.org/x/mod/modfile"
)

// how a reference was tied to a change
const (
	MatchSymbol    = "symbol"    // same package and symbol
	MatchType      = "type"      // the change is to type T and the ref is T.X
	MatchPackage   = "package"   // the whole package was removed
	MatchInterface = "interface" // interface I gained a method and the ref names I
)

// Hit is one place in the project that an incompatible change touches
type Hit struct {
	usage.Ref
	Change drift.Change `json:"change"`
	Match  string       `json:"match"`
}

// Report is the impact of moving one module from From to To in one project
type Report struct {
	Project  string         `json:"project"` // main module path
	Dir      string         `json:"dir"`
	Module   string         `json:"module"`
	From     string         `json:"from"` // version go.mod requires now
	To       string         `json:"to"`
	Step     versions.Step  `json:"step"`
	Status   drift.Status   `json:"status"`            // verdict of the plain api diff
	Replace  string         `json:"replace,omitempty"` // go.mod replace target, the diff still uses proxy releases
	Refs     int            `json:"refs"`              // places the project uses the module
	Breaking int            `json:"breaking_changes"`  // incompatible changes in the diff
	Hits     []Hit          `json:"hits"`
	Unused   []drift.Change `json:"unused_breaking"` // incompatible changes nothing in the project touches
	Errors   []string       `json:"errors,omitempty"`
}

// Affected is true when at least one used symbol breaks
func (r *Report) Affected() bool { return len(r.Hits) > 0 }

// Symbols counts the distinct changed symbols the hits point at
func (r *Report) Symbols() int {
	seen := map[string]bool{}
	for _, h := range r.Hits {
		seen[h.Change.Package+"."+h.Change.Symbol] = true
	}
	return len(seen)
}

// Required reads the version of module that dir/go.mod requires, and its replace target if any
func Required(dir, module string) (version, replace string, err error) {
	name := filepath.Join(dir, "go.mod")
	b, err := os.ReadFile(name)
	if err != nil {
		return "", "", err
	}
	f, err := modfile.Parse(name, b, nil) // not ParseLax, that one drops replace lines
	if err != nil {
		return "", "", err
	}
	for _, r := range f.Require {
		if r.Mod.Path == module {
			version = r.Mod.Version
		}
	}
	if version == "" {
		return "", "", fmt.Errorf("%s does not require %s", name, module)
	}
	for _, r := range f.Replace {
		if r.Old.Path == module && (r.Old.Version == "" || r.Old.Version == version) {
			replace = r.New.Path
			if r.New.Version != "" {
				replace += "@" + r.New.Version
			}
		}
	}
	return version, replace, nil
}

// Build fills a report from the usage of the project and the diff of the module
func Build(res *usage.Result, diff *drift.Report) *Report {
	r := &Report{
		Project: res.Module, Dir: res.Dir,
		Module: diff.Module, From: diff.Old, To: diff.New,
		Step: diff.Step, Status: diff.Status,
		Hits: []Hit{}, Unused: []drift.Change{},
	}
	r.Errors = append(r.Errors, res.Errors...)
	r.Errors = append(r.Errors, diff.Errors...)
	var refs []usage.Ref
	for _, ref := range res.Refs {
		if ref.Module == diff.Module {
			refs = append(refs, ref)
		}
	}
	r.Refs = len(refs)
	changes := breakingChanges(diff)
	r.Breaking = len(changes)
	for _, c := range changes {
		used := false
		for _, ref := range refs {
			if m := match(ref, c); m != "" {
				r.Hits = append(r.Hits, Hit{Ref: ref, Change: c, Match: m})
				used = true
			}
		}
		if !used {
			r.Unused = append(r.Unused, c)
		}
	}
	sort.SliceStable(r.Hits, func(i, j int) bool {
		a, b := r.Hits[i], r.Hits[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	return r
}

// breakingChanges gives the incompatible changes once each
func breakingChanges(diff *drift.Report) []drift.Change {
	seen := map[drift.Change]bool{}
	var out []drift.Change
	for _, c := range diff.Breaking() {
		c.Symbol, _, _ = strings.Cut(c.Symbol, ", ") // "Base.Label, method set of *Sensor" is the same break as Base.Label
		if seen[c] {
			continue
		}
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// match says how ref is hit by change c, or "" when it is not
func match(ref usage.Ref, c drift.Change) string {
	if ref.Package != c.Package {
		return ""
	}
	switch {
	case c.Symbol == "":
		return MatchPackage // package removed, every use of it breaks
	case ref.Symbol == c.Symbol:
		return MatchSymbol
	case !strings.Contains(c.Symbol, ".") && strings.HasPrefix(ref.Symbol, c.Symbol+"."):
		return MatchType // T removed or changed, so T.Field and T.Method go with it
	case c.Kind == drift.KindAdded && ref.Symbol == owner(c.Symbol):
		return MatchInterface // the only breaking addition is a new interface method, it breaks types that implement I
	}
	return ""
}

func owner(sym string) string {
	o, _, _ := strings.Cut(sym, ".")
	return o
}
