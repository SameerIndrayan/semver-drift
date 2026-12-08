// Package drift compares two releases of a module and classifies each API
// change. The comparison itself is done by golang.org/x/exp/apidiff; this
// package turns its messages into structured records and decides the
// release-level verdict.
package drift

import (
	"fmt"
	"sort"
	"strings"

	"github.com/SameerIndrayan/semver-drift/internal/surface"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
	"golang.org/x/exp/apidiff"
)

// Kind is the shape of one change.
type Kind string

const (
	KindRemoved          Kind = "removed"
	KindSignatureChanged Kind = "signature-changed"
	KindTypeChanged      Kind = "type-changed"
	KindAdded            Kind = "added"
	KindOther            Kind = "other"
)

// Status is the verdict for a release pair.
type Status string

const (
	StatusCompatible Status = "compatible"
	StatusBreaking   Status = "breaking"
	// StatusUnknown means at least one side failed to load or type-check.
	// It is never folded into "compatible".
	StatusUnknown Status = "unknown"
)

// Change is one exported-API difference.
type Change struct {
	Package  string `json:"package"` // full import path
	Symbol   string `json:"symbol"`  // e.g. "Scale" or "Shape.Perimeter"; "" for a whole package
	Kind     Kind   `json:"kind"`
	Breaking bool   `json:"breaking"`
	Message  string `json:"message"` // apidiff's text, after the colon
}

// Report is the comparison of two releases.
type Report struct {
	Module  string         `json:"module"`
	Old     string         `json:"old"`
	New     string         `json:"new"`
	Step    versions.Step  `json:"step"`
	Status  Status         `json:"status"`
	Changes []Change       `json:"changes"`
	Errors  []string       `json:"errors,omitempty"`
	Counts  map[string]int `json:"counts"`
}

// Violation reports whether the pair breaks a semver promise: an
// incompatible change in a patch or minor step of a v1+ module.
func (r *Report) Violation() bool { return r.Status == StatusBreaking && r.Step.Promised() }

// Breaking returns only the incompatible changes.
func (r *Report) Breaking() []Change {
	var out []Change
	for _, c := range r.Changes {
		if c.Breaking {
			out = append(out, c)
		}
	}
	return out
}

// Compare diffs two loaded releases of the same module.
func Compare(old, new *surface.Surface) *Report {
	r := &Report{
		Module:  old.Module,
		Old:     old.Version,
		New:     new.Version,
		Step:    versions.Classify(old.Version, new.Version),
		Changes: []Change{},
		Counts:  map[string]int{},
	}
	if !old.OK() || !new.OK() {
		r.Status = StatusUnknown
		r.Errors = append(prefixAll(old.Version+": ", old.Errors), prefixAll(new.Version+": ", new.Errors)...)
		if len(old.Packages) == 0 && len(old.Errors) == 0 {
			r.Errors = append(r.Errors, old.Version+": no importable packages")
		}
		if len(new.Packages) == 0 && len(new.Errors) == 0 {
			r.Errors = append(r.Errors, new.Version+": no importable packages")
		}
		return r
	}
	rep, err := safeModuleChanges(old, new)
	if err != nil {
		r.Status = StatusUnknown
		r.Errors = append(r.Errors, err.Error())
		return r
	}
	r.Status = StatusCompatible
	seen := map[Change]bool{}
	for _, ac := range rep.Changes {
		c := Parse(old.Module, ac.Message, !ac.Compatible)
		// apidiff can report a method of an embedded type once per path
		// through which it is reached; count each change once.
		if seen[c] {
			continue
		}
		seen[c] = true
		r.Changes = append(r.Changes, c)
		if c.Breaking {
			r.Status = StatusBreaking
		}
		r.Counts[string(c.Kind)]++
	}
	sort.SliceStable(r.Changes, func(i, j int) bool {
		a, b := r.Changes[i], r.Changes[j]
		if a.Breaking != b.Breaking {
			return a.Breaking
		}
		if a.Package != b.Package {
			return a.Package < b.Package
		}
		return a.Symbol < b.Symbol
	})
	return r
}

// Parse turns one apidiff message into a Change. apidiff writes symbols of
// the module's root package bare ("Scale: removed") and symbols of other
// packages with a relative prefix ("./units.Pi: changed from ...").
func Parse(modPath, msg string, breaking bool) Change {
	c := Change{Package: modPath, Breaking: breaking, Kind: KindOther}
	subject, detail, ok := strings.Cut(msg, ": ")
	if !ok {
		c.Message = msg
		return c
	}
	c.Message = detail
	if pkg, ok := strings.CutPrefix(subject, "package "); ok {
		// Whole-package additions and removals: "package example.com/m/x: added".
		c.Package = pkg
	} else if strings.HasPrefix(subject, "./") {
		rel := strings.TrimPrefix(subject, "./")
		dir, base := "", rel
		if i := strings.LastIndex(rel, "/"); i >= 0 {
			dir, base = rel[:i+1], rel[i+1:]
		}
		pkg, sym, _ := strings.Cut(base, ".")
		c.Package = modPath + "/" + dir + pkg
		c.Symbol = sym
	} else {
		c.Symbol = subject
	}
	switch {
	case detail == "removed":
		c.Kind = KindRemoved
	case detail == "added":
		c.Kind = KindAdded
	case strings.HasPrefix(detail, "changed from func"):
		c.Kind = KindSignatureChanged
	case strings.HasPrefix(detail, "changed from"):
		c.Kind = KindTypeChanged
	}
	return c
}

// safeModuleChanges runs apidiff and turns a panic inside it (it has had
// crashes on type kinds it did not know) into an error, so that one odd
// release yields "unknown" instead of stopping a whole study.
func safeModuleChanges(old, new *surface.Surface) (rep apidiff.Report, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("apidiff failed: %v", p)
		}
	}()
	rep = apidiff.ModuleChanges(
		&apidiff.Module{Path: old.Module, Packages: old.Packages},
		&apidiff.Module{Path: new.Module, Packages: new.Packages},
	)
	return rep, nil
}

func prefixAll(p string, xs []string) []string {
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		out = append(out, p+x)
	}
	return out
}
