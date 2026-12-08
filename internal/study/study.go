// Package study runs the first research question over the whole sample:
// what share of release pairs, per semver step, contains at least one
// incompatible API change. It analyses every selected pair of every module
// with one job limit shared by all modules, keeps the verdicts, and tallies
// them into the findings table.
package study

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/history"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

// Steps are the pair kinds the study covers: v1+ patch, v1+ minor, and v0.
// The committed sample has no other kind (major steps cannot occur inside
// one module path), but a refreshed one might; those pairs are counted as
// skipped.
var Steps = []versions.Step{versions.StepPatch, versions.StepMinor, versions.StepV0}

// Pair is the verdict for one release pair. Only the incompatible changes
// are kept; compatible ones (additions) are counted.
type Pair struct {
	Old          string         `json:"old"`
	New          string         `json:"new"`
	Step         versions.Step  `json:"step"`
	Status       drift.Status   `json:"status"`
	Incompatible int            `json:"incompatible_changes"`
	Compatible   int            `json:"compatible_changes"`
	Changes      []drift.Change `json:"changes,omitempty"`
	Reason       string         `json:"unknown_reason,omitempty"`
	Errors       []string       `json:"errors,omitempty"`
}

// Module is one sampled module and its studied pairs.
type Module struct {
	Module   string `json:"module"`
	License  string `json:"license,omitempty"`
	Releases int    `json:"releases"`
	Pairs    []Pair `json:"pairs"`
}

// Row is one line of the findings table.
type Row struct {
	// Label is "patch", "minor", "patch+minor" (both promised steps
	// together) or "v0".
	Label string `json:"label"`
	// Modules have at least one pair of this kind; ModulesBreaking at
	// least one breaking pair of this kind.
	Modules         int `json:"modules"`
	ModulesBreaking int `json:"modules_breaking"`
	Pairs           int `json:"pairs"`
	Compatible      int `json:"compatible"`
	Breaking        int `json:"breaking"`
	Unknown         int `json:"unknown"`
	// Share is Breaking / (Compatible + Breaking): unknown pairs are left
	// out of the denominator, not counted as compatible. CILow and CIHigh
	// are its 95% Wilson interval, treating pairs as independent.
	Share  float64 `json:"share"`
	CILow  float64 `json:"ci95_low"`
	CIHigh float64 `json:"ci95_high"`
	// Floor and Ceiling bound the share over all pairs: every unknown
	// compatible (Breaking / Pairs) or every unknown breaking
	// ((Breaking + Unknown) / Pairs).
	Floor   float64 `json:"floor"`
	Ceiling float64 `json:"ceiling"`
}

// Skipped is a sampled module or pair the study does not analyse, and why.
type Skipped struct {
	Module string `json:"module"`
	Pair   string `json:"pair,omitempty"`
	Why    string `json:"why"`
}

// Result is everything the study writes to study.json.
type Result struct {
	SampleModules int             `json:"sample_modules"`
	Steps         []versions.Step `json:"steps"`
	Rows          []Row           `json:"rows"`
	// Retried counts pairs analysed again after a network failure (a pair
	// retried twice counts twice).
	Retried int `json:"retried"`
	// NetworkWaits counts the times the study paused until the network
	// answered again (Options.Probe).
	NetworkWaits int `json:"network_waits"`
	// UnknownReasons counts unknown pairs by Reason.
	UnknownReasons map[string]int `json:"unknown_reasons"`
	Modules        []Module       `json:"modules"`
	Skipped        []Skipped      `json:"skipped"`
}

// Options control Run.
type Options struct {
	// Jobs is how many pairs are analysed at the same time, across all
	// modules (at least 1).
	Jobs int
	// Forget, when set, is called once no remaining pair needs a release,
	// so the caller can free it (analyze.Analyzer.Forget).
	Forget func(module, version string)
	// Progress, when set, is called after each pair, one call at a time.
	Progress func(done, total int, module string, p Pair)
	// Retries is how many more passes are made over the pairs that came
	// out unknown for a network reason. Each pass waits RetryWait first.
	Retries   int
	RetryWait time.Duration
	// Probe, when set, is asked whether the network is back after a pair
	// fails for a network reason. The failing worker waits, asking every
	// ProbeEvery, until Probe returns nil (at most MaxWait), and then
	// analyses the pair again; other workers that fail meanwhile queue
	// behind it. This keeps a temporary block by the proxy from turning
	// hundreds of pairs into unknowns.
	Probe      func(ctx context.Context) error
	ProbeEvery time.Duration
	MaxWait    time.Duration
}

// waiter serialises the waits for the network to come back.
type waiter struct {
	mu    sync.Mutex
	opt   Options
	Waits int
}

// wait blocks until opt.Probe succeeds or MaxWait passes. It reports
// whether the network answered.
func (w *waiter) wait(ctx context.Context) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	deadline := time.Now().Add(w.opt.MaxWait)
	for first := true; ; first = false {
		if w.opt.Probe(ctx) == nil {
			return true
		}
		if first {
			w.Waits++
		}
		if !time.Now().Before(deadline) {
			return false
		}
		select {
		case <-time.After(w.opt.ProbeEvery):
		case <-ctx.Done():
			return false
		}
	}
}

type job struct {
	mod, pair int
	module    string
	p         versions.Pair
}

// Run analyses every pair of ms whose step is in Steps. A pair the Differ
// rejects is recorded as unknown with the error; Run fails only when ctx
// ends before every pair is done.
func Run(ctx context.Context, d history.Differ, ms []sample.Module, opt Options) (*Result, error) {
	res := &Result{SampleModules: len(ms), Steps: Steps, UnknownReasons: map[string]int{}, Modules: []Module{}, Skipped: []Skipped{}}
	var jobs []job
	for _, m := range ms {
		switch {
		case m.Error != "":
			res.Skipped = append(res.Skipped, Skipped{Module: m.Module, Why: "release list: " + m.Error})
			continue
		case len(m.Releases) == 0:
			res.Skipped = append(res.Skipped, Skipped{Module: m.Module, Why: "no tagged release"})
			continue
		case len(m.Pairs) == 0:
			res.Skipped = append(res.Skipped, Skipped{Module: m.Module, Why: "one tagged release, no pair"})
			continue
		}
		mi := len(res.Modules)
		res.Modules = append(res.Modules, Module{Module: m.Module, License: m.License, Releases: len(m.Releases), Pairs: []Pair{}})
		for _, p := range m.Pairs {
			if !studied(p.Step) {
				res.Skipped = append(res.Skipped, Skipped{Module: m.Module, Pair: p.Old + ".." + p.New, Why: "step " + string(p.Step)})
				continue
			}
			res.Modules[mi].Pairs = append(res.Modules[mi].Pairs, Pair{})
			jobs = append(jobs, job{mod: mi, pair: len(res.Modules[mi].Pairs) - 1, module: m.Module, p: p})
		}
	}

	w := &waiter{opt: opt}
	if err := pass(ctx, d, res, jobs, opt, w); err != nil {
		return nil, err
	}
	for try := 0; try < opt.Retries; try++ {
		var again []job
		for _, j := range jobs {
			if res.Modules[j.mod].Pairs[j.pair].Reason == "network" {
				again = append(again, j)
			}
		}
		if len(again) == 0 {
			break
		}
		select {
		case <-time.After(opt.RetryWait):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		res.Retried += len(again)
		if err := pass(ctx, d, res, again, opt, w); err != nil {
			return nil, err
		}
	}
	for _, m := range res.Modules {
		for _, p := range m.Pairs {
			if p.Status == drift.StatusUnknown {
				res.UnknownReasons[p.Reason]++
			}
		}
	}
	res.NetworkWaits = w.Waits
	res.Rows = Tabulate(res.Modules)
	return res, nil
}

// pass analyses jobs with at most opt.Jobs in flight and stores each
// result in res. A release is handed to opt.Forget after its last pair in
// this pass.
func pass(ctx context.Context, d history.Differ, res *Result, jobs []job, opt Options, w *waiter) error {
	uses := map[string]int{} // module@version -> pairs still to run
	for _, j := range jobs {
		uses[j.module+"@"+j.p.Old]++
		uses[j.module+"@"+j.p.New]++
	}
	n := opt.Jobs
	if n < 1 {
		n = 1
	}
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		done int
		sem  = make(chan struct{}, n)
	)
	for _, j := range jobs {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			out := analyse(ctx, d, j.module, j.p)
			for tries := 0; out.Reason == "network" && opt.Probe != nil && tries < 3; tries++ {
				if !w.wait(ctx) {
					break
				}
				out = analyse(ctx, d, j.module, j.p)
			}
			mu.Lock()
			defer mu.Unlock()
			res.Modules[j.mod].Pairs[j.pair] = out
			done++
			for _, v := range []string{j.p.Old, j.p.New} {
				k := j.module + "@" + v
				if uses[k]--; uses[k] == 0 && opt.Forget != nil {
					opt.Forget(j.module, v)
				}
			}
			if opt.Progress != nil {
				opt.Progress(done, len(jobs), j.module, out)
			}
		}()
	}
	wg.Wait()
	if done < len(jobs) {
		return fmt.Errorf("study stopped after %d of %d pairs: %w", done, len(jobs), ctx.Err())
	}
	return nil
}

func studied(s versions.Step) bool {
	for _, t := range Steps {
		if s == t {
			return true
		}
	}
	return false
}

// maxErrors and maxErrorLen cap what is kept of an unknown pair's errors;
// a release that does not type-check can produce hundreds of lines.
const (
	maxErrors   = 3
	maxErrorLen = 300
)

func analyse(ctx context.Context, d history.Differ, module string, p versions.Pair) Pair {
	out := Pair{Old: p.Old, New: p.New, Step: p.Step}
	r, _, err := d.Diff(ctx, module, p.Old, p.New)
	if err != nil {
		out.Status = drift.StatusUnknown
		out.Errors = []string{err.Error()}
		out.Reason = Reason(out.Errors)
		return out
	}
	out.Status = r.Status
	for _, c := range r.Changes {
		if c.Breaking {
			out.Incompatible++
			out.Changes = append(out.Changes, c)
		} else {
			out.Compatible++
		}
	}
	if r.Status == drift.StatusUnknown {
		for i, e := range r.Errors {
			if i == maxErrors {
				out.Errors = append(out.Errors, fmt.Sprintf("(%d more)", len(r.Errors)-maxErrors))
				break
			}
			if len(e) > maxErrorLen {
				e = e[:maxErrorLen] + "..."
			}
			out.Errors = append(out.Errors, e)
		}
		out.Reason = Reason(r.Errors)
	}
	return out
}

// Reasons for an unknown pair, most specific first. A pair gets the first
// reason that any of its errors matches.
var reasons = []struct {
	name     string
	patterns []string
}{
	// The network failed (the go command fetching a dependency, the proxy
	// or the checksum database timing out). Transient: Run retries these.
	{"network", []string{"dial tcp", "i/o timeout", "timed out", "TLS handshake", "connection reset",
		"connection refused", "no such host", "unexpected EOF", "HTTP 429", "HTTP 500", "HTTP 502", "HTTP 503", "HTTP 504"}},
	// The zip did not match the checksum database, or could not be checked.
	{"checksum", []string{"checksum mismatch", "cannot verify", "SECURITY ERROR"}},
	// The zip could not be downloaded or was refused by the extractor.
	{"download", []string{"zip ", "unsafe module zip", "not found"}},
	// The release's go.mod needs a newer Go than the one running the study
	// (a "tool" directive, "go 1.24", ...); toolchain switching is off.
	{"needs newer go", []string{"unknown directive", "requires go >=", "invalid go version", "go.mod requires go"}},
	// The go command could not resolve the release's dependencies.
	{"dependencies", []string{"cannot find module providing package", "missing go.sum entry", "unknown revision",
		"no required module provides package", "invalid version", "malformed module path", "errors parsing go.mod",
		"verifying ", "reading ", "go: "}},
	// The code is written for another operating system: the default
	// build context (the host) lacks the symbols it uses.
	{"other platform", []string{"undefined: syscall.", "golang.org/x/sys/windows", "build constraints exclude all Go files"}},
	{"no packages", []string{"no importable packages"}},
	{"apidiff", []string{"apidiff failed"}},
	// go/types rejected the source as loaded here.
	{"type-check", []string{"undefined:", "cannot use", "could not import", "declared and not used", "imported and not used",
		"mismatched types", "too many arguments", "not enough arguments", "has no field or method", "redeclared", "invalid operation"}},
}

// goPos matches a file position such as /abs/path/file.go:12:5: so that
// words inside the cache directory's path cannot match a pattern.
var goPos = regexp.MustCompile(`\S+\.go:\d+(:\d+)?:`)

// Reason sorts the errors of an unknown pair into one cause, the first of
// reasons that any error matches, or "other". The patterns are messages
// the pipeline and the go command produce; they were checked against the
// unknown pairs of the real study (docs/HOW_IT_WORKS.md, section 8).
func Reason(errs []string) string {
	clean := make([]string, len(errs))
	for i, e := range errs {
		clean[i] = goPos.ReplaceAllString(e, "POS:")
	}
	for _, r := range reasons {
		for _, e := range clean {
			for _, p := range r.patterns {
				if strings.Contains(e, p) {
					return r.name
				}
			}
		}
	}
	return "other"
}

// rowSteps maps each table row to the steps it covers.
var rowSteps = []struct {
	label string
	steps []versions.Step
}{
	{"patch", []versions.Step{versions.StepPatch}},
	{"minor", []versions.Step{versions.StepMinor}},
	{"patch+minor", []versions.Step{versions.StepPatch, versions.StepMinor}},
	{"v0", []versions.Step{versions.StepV0}},
}

// Tabulate counts pairs and modules for each row of the findings table.
func Tabulate(ms []Module) []Row {
	rows := make([]Row, 0, len(rowSteps))
	for _, rs := range rowSteps {
		r := Row{Label: rs.label}
		for _, m := range ms {
			any, broke := false, false
			for _, p := range m.Pairs {
				if !in(p.Step, rs.steps) {
					continue
				}
				any = true
				r.Pairs++
				switch p.Status {
				case drift.StatusCompatible:
					r.Compatible++
				case drift.StatusBreaking:
					r.Breaking++
					broke = true
				default:
					r.Unknown++
				}
			}
			if any {
				r.Modules++
			}
			if broke {
				r.ModulesBreaking++
			}
		}
		if a := r.Compatible + r.Breaking; a > 0 {
			r.Share = float64(r.Breaking) / float64(a)
			r.CILow, r.CIHigh = Wilson(r.Breaking, a)
		}
		if r.Pairs > 0 {
			r.Floor = float64(r.Breaking) / float64(r.Pairs)
			r.Ceiling = float64(r.Breaking+r.Unknown) / float64(r.Pairs)
		}
		rows = append(rows, r)
	}
	return rows
}

func in(s versions.Step, ss []versions.Step) bool {
	for _, t := range ss {
		if s == t {
			return true
		}
	}
	return false
}

// Wilson returns the 95% Wilson score interval for k successes in n
// trials. Unlike p +- 1.96*sqrt(p(1-p)/n) it stays inside [0, 1] and does
// not collapse to a single point when k is 0 or n.
func Wilson(k, n int) (lo, hi float64) {
	if n == 0 {
		return 0, 0
	}
	const z = 1.959963984540054
	p := float64(k) / float64(n)
	nf := float64(n)
	den := 1 + z*z/nf
	center := (p + z*z/(2*nf)) / den
	half := z / den * math.Sqrt(p*(1-p)/nf+z*z/(4*nf*nf))
	return math.Max(0, center-half), math.Min(1, center+half)
}

// TopBreaking returns up to n modules with the most breaking promised
// (patch or minor) pairs, most first, ties by module path.
func TopBreaking(ms []Module, n int) []Row {
	var out []Row
	for _, m := range ms {
		r := Tabulate([]Module{m})[2] // patch+minor
		if r.Breaking == 0 {
			continue
		}
		r.Label = m.Module
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Breaking != out[j].Breaking {
			return out[i].Breaking > out[j].Breaking
		}
		return out[i].Label < out[j].Label
	})
	if len(out) > n {
		out = out[:n]
	}
	return out
}
