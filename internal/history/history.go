// Package history analyses every consecutive release pair of one module and
// collects the results into a timeline: the module's full record of
// compatible, breaking and unknown releases.
package history

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
	"golang.org/x/mod/semver"
)

// Differ is the part of analyze.Analyzer that history needs. It must be
// safe for concurrent use.
type Differ interface {
	Diff(ctx context.Context, module, old, new string) (*drift.Report, analyze.Timing, error)
}

// Pair is the verdict for one consecutive pair, with its changes.
type Pair struct {
	Old          string         `json:"old"`
	New          string         `json:"new"`
	Step         versions.Step  `json:"step"`
	Status       drift.Status   `json:"status"`
	Violation    bool           `json:"violation"`
	Incompatible int            `json:"incompatible_changes"`
	Compatible   int            `json:"compatible_changes"`
	FromStore    bool           `json:"from_store"`
	Changes      []drift.Change `json:"changes"`
	Errors       []string       `json:"errors,omitempty"`
}

// Tally counts pairs by verdict.
type Tally struct {
	Pairs      int `json:"pairs"`
	Compatible int `json:"compatible"`
	Breaking   int `json:"breaking"`
	Unknown    int `json:"unknown"`
}

func (t *Tally) add(s drift.Status) {
	t.Pairs++
	switch s {
	case drift.StatusCompatible:
		t.Compatible++
	case drift.StatusBreaking:
		t.Breaking++
	default:
		t.Unknown++
	}
}

// Summary totals a timeline. Violations counts breaking patch and minor
// pairs (v1 and later), the releases that broke a semver promise. Steps
// has one tally per step kind that occurs.
type Summary struct {
	Releases   int `json:"releases"`
	Violations int `json:"violations"`
	Tally
	Steps map[versions.Step]*Tally `json:"steps"`
}

// Timeline is the analysed release history of one module.
type Timeline struct {
	Module   string           `json:"module"`
	License  string           `json:"license,omitempty"`
	Releases []sample.Release `json:"releases"`
	Pairs    []Pair           `json:"pairs"`
	Summary  Summary          `json:"summary"`
}

// Options control Build.
type Options struct {
	// Jobs is how many pairs are analysed at the same time (at least 1).
	Jobs int
	// Progress, when set, is called after each pair finishes, from one
	// goroutine at a time, with the number of pairs done so far.
	Progress func(done, total int, p Pair)
}

// Build analyses every pair of m with at most opt.Jobs pairs in flight.
// The pairs come out in release order whatever order they finish in. A pair
// that cannot be analysed is "unknown" in the timeline; Build only fails
// when m has no usable release list or the Differ rejects its arguments.
func Build(ctx context.Context, d Differ, m sample.Module, opt Options) (*Timeline, error) {
	if m.Error != "" {
		return nil, fmt.Errorf("%s: %s", m.Module, m.Error)
	}
	if len(m.Releases) == 0 {
		return nil, fmt.Errorf("%s: no tagged releases", m.Module)
	}
	jobs := opt.Jobs
	if jobs < 1 {
		jobs = 1
	}
	tl := &Timeline{Module: m.Module, License: m.License, Releases: m.Releases, Pairs: make([]Pair, len(m.Pairs))}
	errs := make([]error, len(m.Pairs))

	var (
		wg   sync.WaitGroup
		mu   sync.Mutex // serialises Progress
		done int
		sem  = make(chan struct{}, jobs)
	)
	for i, p := range m.Pairs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			r, tm, err := d.Diff(ctx, m.Module, p.Old, p.New)
			if err != nil {
				errs[i] = fmt.Errorf("%s..%s: %w", p.Old, p.New, err)
				return
			}
			tl.Pairs[i] = fromReport(p, r, tm.FromStore)
			if opt.Progress != nil {
				mu.Lock()
				done++
				opt.Progress(done, len(m.Pairs), tl.Pairs[i])
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	tl.Summary = summarize(len(m.Releases), tl.Pairs)
	return tl, nil
}

// FromReports builds a timeline out of reports analysed earlier, for
// example the ones a store holds. nothing is analysed. the pairs need not
// be consecutive releases, releases lists every version some pair names
func FromReports(module string, reps []*drift.Report) *Timeline {
	tl := &Timeline{Module: module, Releases: []sample.Release{}, Pairs: []Pair{}}
	seen := map[string]bool{}
	for _, r := range reps {
		p := versions.Pair{Old: r.Old, New: r.New, Step: r.Step} // the store already checked the step against the versions
		tl.Pairs = append(tl.Pairs, fromReport(p, r, true))
		for _, v := range []string{r.Old, r.New} {
			if !seen[v] {
				seen[v] = true
				tl.Releases = append(tl.Releases, sample.Release{Version: v})
			}
		}
	}
	sort.Slice(tl.Releases, func(i, j int) bool { return semver.Compare(tl.Releases[i].Version, tl.Releases[j].Version) < 0 })
	tl.Summary = summarize(len(tl.Releases), tl.Pairs)
	return tl
}

// fromReport keeps the step of the release list (which knows the module
// path) and the verdict and changes of the report.
func fromReport(p versions.Pair, r *drift.Report, fromStore bool) Pair {
	out := Pair{
		Old: p.Old, New: p.New, Step: p.Step, Status: r.Status,
		Violation: r.Status == drift.StatusBreaking && p.Step.Promised(),
		FromStore: fromStore, Changes: r.Changes, Errors: r.Errors,
	}
	if out.Changes == nil {
		out.Changes = []drift.Change{}
	}
	for _, c := range r.Changes {
		if c.Breaking {
			out.Incompatible++
		} else {
			out.Compatible++
		}
	}
	return out
}

func summarize(releases int, pairs []Pair) Summary {
	s := Summary{Releases: releases, Steps: map[versions.Step]*Tally{}}
	for _, p := range pairs {
		s.Tally.add(p.Status)
		if s.Steps[p.Step] == nil {
			s.Steps[p.Step] = &Tally{}
		}
		s.Steps[p.Step].add(p.Status)
		if p.Violation {
			s.Violations++
		}
	}
	return s
}
