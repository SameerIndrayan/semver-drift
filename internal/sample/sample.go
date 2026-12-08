// Package sample builds the study sample: which modules are analysed and the
// release history of each, from the module proxy and deps.dev.
//
// Selection rule: the modules are the direct (non-"// indirect")
// requirements in the go.mod of a pinned, widely used Go project, minus
// prefixes the project builds itself. The rule is mechanical so anyone can
// rerun it and get the same list for the same pinned version.
package sample

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// Rule is the stated selection rule, saved next to the data.
type Rule struct {
	SourceModule  string   `json:"source_module"`
	SourceVersion string   `json:"source_version"`
	Exclude       []string `json:"exclude_prefixes"`
	Description   string   `json:"description"`
	RetrievedAt   string   `json:"retrieved_at"`
}

// Release is one tagged release and when it was published.
type Release struct {
	Version   string `json:"version"`
	Published string `json:"published,omitempty"` // RFC 3339, from deps.dev
}

// Module is the release history of one sampled module.
type Module struct {
	Module      string          `json:"module"`
	License     string          `json:"license"`
	Releases    []Release       `json:"releases"`
	Pairs       []versions.Pair `json:"pairs"`
	Retractions int             `json:"retractions"`
	Error       string          `json:"error,omitempty"`
}

// DirectRequires returns the module paths that gomod requires directly,
// sorted, without paths that start with one of the excluded prefixes.
func DirectRequires(gomod []byte, exclude []string) ([]string, error) {
	f, err := modfile.ParseLax("go.mod", gomod, nil)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range f.Require {
		if r.Indirect || hasAnyPrefix(r.Mod.Path, exclude) {
			continue
		}
		out = append(out, r.Mod.Path)
	}
	sort.Strings(out)
	return out, nil
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// Select applies the rule and returns the sampled module paths.
func Select(ctx context.Context, c *proxy.Client, rule Rule) ([]string, error) {
	gomod, err := c.GoMod(ctx, rule.SourceModule, rule.SourceVersion)
	if err != nil {
		return nil, err
	}
	return DirectRequires(gomod, rule.Exclude)
}

// History collects the release history of one module. Network failures for
// one module are recorded in Module.Error rather than stopping the run.
func History(ctx context.Context, c *proxy.Client, path string) Module {
	m := Module{Module: path, Releases: []Release{}, Pairs: []versions.Pair{}}
	list, err := c.List(ctx, path)
	if err != nil {
		m.Error = err.Error()
		return m
	}
	// The go command reads retractions from the go.mod of the highest
	// release, so do the same.
	all := versions.Releases(path, list, nil)
	var retracted []versions.Retraction
	if len(all) > 0 {
		latest := all[len(all)-1]
		if gomod, err := c.GoMod(ctx, path, latest); err == nil {
			retracted, _ = versions.ParseRetractions(gomod)
		}
		if meta, err := c.DepsDevVersion(ctx, path, latest); err == nil {
			m.License = strings.Join(meta.Licenses, " AND ")
		}
	}
	rel := versions.Releases(path, list, retracted)
	m.Retractions = len(all) - len(rel)
	published := map[string]string{}
	if pvs, err := c.DepsDevPackage(ctx, path); err == nil {
		for _, pv := range pvs {
			if !pv.PublishedAt.IsZero() {
				published[pv.Version] = pv.PublishedAt.UTC().Format(time.RFC3339)
			}
		}
	}
	for _, v := range rel {
		m.Releases = append(m.Releases, Release{Version: v, Published: published[v]})
	}
	vs := make([]string, len(m.Releases))
	for i, r := range m.Releases {
		vs[i] = r.Version
	}
	m.Pairs = versions.Pairs(path, vs)
	if m.Pairs == nil {
		m.Pairs = []versions.Pair{}
	}
	return m
}

// StepCounts tallies the release pairs of a sample by step.
func StepCounts(ms []Module) map[versions.Step]int {
	out := map[versions.Step]int{}
	for _, m := range ms {
		for _, p := range m.Pairs {
			out[p.Step]++
		}
	}
	return out
}

// Validate checks the invariants of a saved sample: releases strictly
// increasing and belonging to the module path, pairs consistent with
// releases and with versions.ClassifyIn.
func Validate(ms []Module) error {
	for _, m := range ms {
		for _, r := range m.Releases {
			if !versions.InPath(m.Module, r.Version) {
				return fmt.Errorf("%s: release %s does not belong to the path", m.Module, r.Version)
			}
		}
		for i := 1; i < len(m.Releases); i++ {
			if semver.Compare(m.Releases[i-1].Version, m.Releases[i].Version) >= 0 {
				return fmt.Errorf("%s: releases out of order at %s", m.Module, m.Releases[i].Version)
			}
		}
		if len(m.Releases) > 0 && len(m.Pairs) != len(m.Releases)-1 {
			return fmt.Errorf("%s: %d pairs for %d releases", m.Module, len(m.Pairs), len(m.Releases))
		}
		for i, p := range m.Pairs {
			if p.Old != m.Releases[i].Version || p.New != m.Releases[i+1].Version {
				return fmt.Errorf("%s: pair %d is %s..%s", m.Module, i, p.Old, p.New)
			}
			if got := versions.ClassifyIn(m.Module, p.Old, p.New); got != p.Step {
				return fmt.Errorf("%s: %s..%s saved as %s, classifies as %s", m.Module, p.Old, p.New, p.Step, got)
			}
		}
	}
	return nil
}
