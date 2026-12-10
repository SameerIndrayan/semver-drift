// Package eval scores impact predictions against go build on pinned open source consumer projects
package eval

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/SameerIndrayan/semver-drift/internal/impact"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/study"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
	"github.com/SameerIndrayan/semver-drift/internal/warnings"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/semver"
)

// Consumer is one open source project pinned at a release
type Consumer struct {
	Module    string `json:"module"`
	Version   string `json:"version"`
	Published string `json:"published"` // release time from the proxy, the pin rule is about it
}

// ReadConsumers reads the pinned consumer list
func ReadConsumers(r io.Reader) ([]Consumer, error) {
	var cs []Consumer
	if err := json.NewDecoder(r).Decode(&cs); err != nil {
		return nil, err
	}
	for _, c := range cs {
		if c.Module == "" || !semver.IsValid(c.Version) {
			return nil, fmt.Errorf("consumer %q: bad version %q", c.Module, c.Version)
		}
	}
	return cs, nil
}

// Upgrade is one dependency of a consumer moved to a newer release with go get
type Upgrade struct {
	Consumer   string   `json:"consumer"`
	Version    string   `json:"version"`
	Module     string   `json:"module"`
	From       string   `json:"from"`       // what the consumer go.mod requires
	Candidates []string `json:"candidates"` // releases to try with go get, newest first
}

// ID names an upgrade in file names and logs
func (u Upgrade) ID() string { return u.Consumer + "@" + u.Version + "+" + u.Module }

// Upgrades lists the direct requirements of a consumer go.mod that are sample modules with a newer release,
// each with its newer releases newest first, at most n of them when n > 0
func Upgrades(c Consumer, gomod []byte, mods []sample.Module, n int) ([]Upgrade, error) {
	f, err := modfile.ParseLax("go.mod", gomod, nil)
	if err != nil {
		return nil, err
	}
	rel := map[string][]string{}
	for _, m := range mods {
		for _, r := range m.Releases {
			rel[m.Module] = append(rel[m.Module], r.Version) // retracted and pre-release ones are already left out of the sample
		}
	}
	var out []Upgrade
	for _, r := range f.Require {
		vs, ok := rel[r.Mod.Path]
		if r.Indirect || !ok {
			continue // only code the consumer imports itself, and only modules the study knows
		}
		var newer []string
		for _, v := range vs {
			if semver.Compare(v, r.Mod.Version) > 0 && versions.InPath(r.Mod.Path, v) {
				newer = append(newer, v)
			}
		}
		if len(newer) == 0 {
			continue // already on the newest release
		}
		sort.Slice(newer, func(i, j int) bool { return semver.Compare(newer[i], newer[j]) > 0 })
		if n > 0 && len(newer) > n {
			newer = newer[:n]
		}
		out = append(out, Upgrade{Consumer: c.Module, Version: c.Version, Module: r.Mod.Path, From: r.Mod.Version, Candidates: newer})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Module < out[j].Module })
	return out, nil
}

// statuses of an upgrade
const (
	StatusMeasured   = "measured"       // built before and after, every diff known
	StatusBaseline   = "baseline-fails" // the consumer does not build here before the upgrade
	StatusNoChange   = "already-newer"  // the build list already selects the newest release
	StatusNoTarget   = "no-target"      // go get could not apply any candidate here, usually a newer go
	StatusUnknown    = "unknown-diff"   // a diff of a module the consumer uses could not be made
	StatusUnresolved = "not-resolvable" // after go get the go command could not load the module graph
	StatusError      = "error"          // something else failed, see note
)

// ModDiff is the prediction for one module that go get moved and the consumer references
type ModDiff struct {
	Module  string        `json:"module"`
	From    string        `json:"from"`
	To      string        `json:"to"`
	Step    versions.Step `json:"step,omitempty"`
	Refs    int           `json:"refs"`    // places the consumer uses the module
	Raw     int           `json:"raw"`     // incompatible changes in the diff
	Matched int           `json:"matched"` // of those, the ones a reference hits
}

// Line is one predicted file:line with what the prediction says breaks there
type Line struct {
	File    string   `json:"file"`
	Line    int      `json:"line"`
	End     int      `json:"end,omitempty"` // last line of the statement the line starts, an error up to here counts for it
	Symbols []string `json:"symbols"`       // package.symbol: kind, one per change that hits the line
}

func (l Line) key() string { return fmt.Sprintf("%s:%d", l.File, l.Line) }

// Result is one upgrade, measured or not
type Result struct {
	Upgrade
	To       string `json:"to,omitempty"`       // the release go get applied
	Selected string `json:"selected,omitempty"` // version in the build list before, the diff starts here
	Status   string `json:"status"`
	Note     string `json:"note,omitempty"`

	Diffs  []ModDiff             `json:"diffs,omitempty"`  // every referenced module the upgrade moved
	Moved  []string              `json:"moved,omitempty"`  // every module the upgrade moved, module@old..new
	Errors []warnings.BuildError `json:"errors,omitempty"` // compiler errors after the upgrade

	Predicted []Line                `json:"predicted,omitempty"` // lines impact reports
	TP        []Line                `json:"true_positive,omitempty"`
	FP        []Line                `json:"false_positive,omitempty"`  // reported, still compiles
	FN        []warnings.BuildError `json:"false_negative,omitempty"`  // first error of each own code error line nothing reported
	ErrLines  int                   `json:"error_lines"`               // distinct own code lines with an error
	Spanned   int                   `json:"spanned,omitempty"`         // error lines matched on another line of a reported statement
	Stopped   bool                  `json:"stopped_at_load,omitempty"` // go build stopped at an import it could not resolve, nothing was type-checked
	Outside   int                   `json:"outside_errors"`            // errors in files of other modules
}

// Raw is the number of incompatible changes over the moved modules, what a raw diff warns about
func (r *Result) Raw() int {
	n := 0
	for _, d := range r.Diffs {
		n += d.Raw
	}
	return n
}

// Warned is true when impact reports at least one line
func (r *Result) Warned() bool { return len(r.Predicted) > 0 }

// Failed is true when go build failed anywhere after the upgrade
func (r *Result) Failed() bool { return r.ErrLines > 0 || r.Outside > 0 }

// SpanFunc gives the last line of the statement that holds file:line, the line itself when it is not known
type SpanFunc func(file string, line int) int

// Score joins the impact reports of every moved module with the compiler errors after the upgrade,
// an error counts for a reported line when it sits on a line of the same statement, nil span means the same line only
func Score(reps []*impact.Report, errs []warnings.BuildError, span SpanFunc) Result {
	var r Result
	idx := map[string]int{}
	for _, rep := range reps {
		d := ModDiff{Module: rep.Module, From: rep.From, To: rep.To, Step: rep.Step, Refs: rep.Refs, Raw: rep.Breaking, Matched: rep.Breaking - len(rep.Unused)}
		r.Diffs = append(r.Diffs, d)
		for _, h := range rep.Hits {
			l := Line{File: h.File, Line: h.Line, End: h.Line}
			if span != nil {
				if end := span(h.File, h.Line); end > h.Line {
					l.End = end
				}
			}
			sym := h.Change.Package + "." + h.Change.Symbol + ": " + string(h.Change.Kind)
			if h.Change.Symbol == "" {
				sym = h.Change.Package + ": package " + string(h.Change.Kind) // whole package removed
			}
			i, ok := idx[l.key()]
			if !ok {
				i = len(r.Predicted)
				idx[l.key()] = i
				r.Predicted = append(r.Predicted, l)
			}
			if !contains(r.Predicted[i].Symbols, sym) {
				r.Predicted[i].Symbols = append(r.Predicted[i].Symbols, sym)
			}
		}
	}
	sort.Slice(r.Predicted, func(i, j int) bool {
		a, b := r.Predicted[i], r.Predicted[j]
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	r.Errors = errs
	for _, e := range errs {
		if LoadError(e.Msg) {
			r.Stopped = true // the other lines were never compiled, so they say nothing either way
		}
	}
	broken := map[string]bool{}
	hitSpan := make([]bool, len(r.Predicted))
	for _, e := range errs {
		if e.Outside {
			r.Outside++
			continue
		}
		k := fmt.Sprintf("%s:%d", e.File, e.Line)
		if broken[k] {
			continue // several errors on one line are one broken line
		}
		broken[k] = true
		r.ErrLines++
		found, exact := false, false
		for i, l := range r.Predicted {
			if l.File == e.File && l.Line <= e.Line && e.Line <= l.End {
				hitSpan[i] = true
				found = true
				exact = exact || e.Line == l.Line
			}
		}
		switch {
		case !found:
			r.FN = append(r.FN, e)
		case !exact:
			r.Spanned++ // only the statement rule matches it
		}
	}
	for i, l := range r.Predicted {
		if hitSpan[i] {
			r.TP = append(r.TP, l)
		} else {
			r.FP = append(r.FP, l)
		}
	}
	return r
}

// LoadError is true for go build errors about finding a package, the build stops there before any type checking
func LoadError(msg string) bool {
	for _, k := range []string{"cannot find module providing package", "no required module provides package", "missing go.sum entry", "is not in std"} {
		if strings.Contains(msg, k) {
			return true
		}
	}
	return false
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// Rate is k of n with a 95% wilson interval
type Rate struct {
	K    int     `json:"k"`
	N    int     `json:"n"`
	Rate float64 `json:"rate"`
	Low  float64 `json:"ci95_low"`
	High float64 `json:"ci95_high"`
}

func rate(k, n int) Rate {
	r := Rate{K: k, N: n}
	if n > 0 {
		r.Rate = float64(k) / float64(n)
		r.Low, r.High = study.Wilson(k, n)
	}
	return r
}

// Confusion is a 2x2 table of a yes or no prediction against what happened
type Confusion struct {
	TP int `json:"tp"` // predicted and happened
	FP int `json:"fp"` // predicted, did not happen
	FN int `json:"fn"` // happened, not predicted
	TN int `json:"tn"` // neither

	Precision Rate `json:"precision"` // tp / (tp + fp)
	Recall    Rate `json:"recall"`    // tp / (tp + fn)
}

func (c *Confusion) add(pred, real bool) {
	switch {
	case pred && real:
		c.TP++
	case pred:
		c.FP++
	case real:
		c.FN++
	default:
		c.TN++
	}
}

func (c *Confusion) finish() {
	c.Precision = rate(c.TP, c.TP+c.FP)
	c.Recall = rate(c.TP, c.TP+c.FN)
}

// Summary adds up the measured upgrades
type Summary struct {
	Upgrades  int            `json:"upgrades"`
	Consumers int            `json:"consumers"` // consumers with at least one measured upgrade
	ByStatus  map[string]int `json:"by_status"`
	Reasons   map[string]int `json:"reasons"` // "status: reason" for upgrades not measured
	Measured  int            `json:"measured"`

	Lines            Confusion `json:"lines"`                   // own code lines: reported vs has a compiler error, no tn, builds stopped at load left out
	Stopped          int       `json:"stopped"`                 // measured upgrades whose build stopped at an unresolvable import
	StoppedPredicted int       `json:"stopped_predicted_lines"` // lines reported in those, never type-checked
	Build            Confusion `json:"build"`                   // upgrades: impact warns vs go build fails anywhere
	OwnCode          Confusion `json:"own_code"`                // upgrades: impact warns vs the consumer's own code fails
	RawBuild         Confusion `json:"raw_build"`               // upgrades: the raw diff has a change vs go build fails anywhere
}

// Tally sums the results, only measured upgrades count
func Tally(rs []Result) Summary {
	s := Summary{Upgrades: len(rs), ByStatus: map[string]int{}, Reasons: map[string]int{}}
	cons := map[string]bool{}
	for i := range rs {
		r := &rs[i]
		s.ByStatus[r.Status]++
		if r.Status != StatusMeasured {
			s.Reasons[r.Status+": "+warnings.Reason(r.Note)]++
			continue
		}
		s.Measured++
		cons[r.Consumer] = true
		if r.Stopped {
			s.Stopped++
			s.StoppedPredicted += len(r.Predicted)
		} else {
			s.Lines.TP += len(r.TP)
			s.Lines.FP += len(r.FP)
			s.Lines.FN += len(r.FN)
		}
		s.Build.add(r.Warned(), r.Failed())
		s.OwnCode.add(r.Warned(), r.ErrLines > 0)
		s.RawBuild.add(r.Raw() > 0, r.Failed())
	}
	s.Consumers = len(cons)
	for _, c := range []*Confusion{&s.Lines, &s.Build, &s.OwnCode, &s.RawBuild} {
		c.finish()
	}
	return s
}
