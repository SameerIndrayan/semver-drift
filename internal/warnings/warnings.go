// Package warnings measures how many raw diff warnings usage matching removes and how many real breaks it misses
package warnings

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/SameerIndrayan/semver-drift/internal/impact"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// Bump is one dependency a consumer moved to a newer release
type Bump struct {
	Module string `json:"module"`
	From   string `json:"from"`
	To     string `json:"to"`
}

// Case is one real upgrade: the consumer code at Version with Module moved From -> To, as the consumer did in Next
type Case struct {
	Consumer string `json:"consumer"`
	Version  string `json:"version"` // consumer release whose code is built
	Next     string `json:"next"`    // the consumer release that made the upgrade
	Bump
}

// ID names a case in file names and logs
func (c Case) ID() string {
	return c.Consumer + "@" + c.Version + "+" + c.Module + "@" + c.To
}

// Bumps lists the direct requirements of newer that require a higher tagged release than older did
func Bumps(older, newer []byte) ([]Bump, error) {
	fo, err := modfile.ParseLax("old/go.mod", older, nil)
	if err != nil {
		return nil, err
	}
	fn, err := modfile.ParseLax("new/go.mod", newer, nil)
	if err != nil {
		return nil, err
	}
	was := map[string]string{}
	for _, r := range fo.Require {
		was[r.Mod.Path] = r.Mod.Version // indirect too, the line still pins a version
	}
	var out []Bump
	for _, r := range fn.Require {
		from, ok := was[r.Mod.Path]
		switch {
		case !ok, r.Indirect: // new dependency or one the consumer does not import itself
			continue
		case !tagged(from) || !tagged(r.Mod.Version): // pseudo versions and pre-releases have no release to diff
			continue
		case semver.Compare(r.Mod.Version, from) <= 0: // same or a downgrade
			continue
		}
		out = append(out, Bump{Module: r.Mod.Path, From: from, To: r.Mod.Version})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Module < out[j].Module })
	return out, nil
}

func tagged(v string) bool {
	return semver.IsValid(v) && semver.Prerelease(v) == "" && !module.IsPseudoVersion(v) && !versions.IsIncompatible(v)
}

// GoOK says whether the go directive of gomod is at most max (like "1.23.4"), no directive counts as old enough
func GoOK(gomod []byte, max string) bool {
	f, err := modfile.ParseLax("go.mod", gomod, nil)
	if err != nil {
		return false
	}
	if f.Go == nil {
		return true
	}
	v := "v" + f.Go.Version
	if !semver.IsValid(v) {
		return false // 1.21rc1 and the like, treat as too new
	}
	return semver.Compare(v, "v"+max) <= 0
}

// GoModSource fetches a go.mod from the proxy, proxy.Client has this method
type GoModSource interface {
	GoMod(ctx context.Context, path, version string) ([]byte, error)
}

// Skip is a consumer release step left out of the cases and why
type Skip struct {
	Consumer string `json:"consumer"`
	Version  string `json:"version"`
	Next     string `json:"next"`
	Reason   string `json:"reason"`
}

// Cases picks the real upgrades: for each module of the sample, newest release step first, the steps whose old go.mod
// the local go can build and that raise at least one direct requirement, at most steps of them per consumer
func Cases(ctx context.Context, src GoModSource, mods []sample.Module, steps int, maxGo string) ([]Case, []Skip) {
	var cases []Case
	var skips []Skip
	for _, m := range mods {
		rs := m.Releases
		taken := 0
		for k := len(rs) - 1; k >= 1 && taken < steps; k-- {
			old, next := rs[k-1].Version, rs[k].Version
			skip := func(reason string) { skips = append(skips, Skip{m.Module, old, next, reason}) }
			gOld, err := src.GoMod(ctx, m.Module, old)
			if err != nil {
				skip("go.mod: " + err.Error())
				continue
			}
			gNew, err := src.GoMod(ctx, m.Module, next)
			if err != nil {
				skip("go.mod: " + err.Error())
				continue
			}
			if !GoOK(gOld, maxGo) {
				skip("needs newer go") // cannot build the consumer here at all
				continue
			}
			bumps, err := Bumps(gOld, gNew)
			if err != nil {
				skip("go.mod: " + err.Error())
				continue
			}
			var kept []Case
			for _, b := range bumps {
				g, err := src.GoMod(ctx, b.Module, b.To)
				if err != nil || !GoOK(g, maxGo) {
					continue // the new dependency release needs a newer go, building it here says nothing
				}
				kept = append(kept, Case{Consumer: m.Module, Version: old, Next: next, Bump: b})
			}
			if len(kept) == 0 {
				continue // a step that upgrades nothing buildable is not counted against the limit
			}
			cases = append(cases, kept...)
			taken++
		}
	}
	return cases, skips
}

// BuildError is one compiler error from go build
type BuildError struct {
	File    string `json:"file"` // slash path relative to the consumer root, the full path when outside it
	Line    int    `json:"line"`
	Col     int    `json:"col,omitempty"`
	Msg     string `json:"msg"`
	Outside bool   `json:"outside,omitempty"` // in another module, not the consumer's own code
}

var errLine = regexp.MustCompile(`^(.+\.go):(\d+)(?::(\d+))?: (.*)$`)

// ParseBuild splits go build output into positioned errors and the other lines that are not package headers,
// root is the consumer dir go ran in and modcache the module cache, outside files are shown relative to it
func ParseBuild(out, root, modcache string) ([]BuildError, []string) {
	var errs []BuildError
	var other []string
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.TrimSpace(line) == "", strings.HasPrefix(line, "#"): // "# pkg/path" header
			continue
		case strings.HasPrefix(line, "\t"): // continuation like "\t\thave (int)"
			continue
		}
		m := errLine.FindStringSubmatch(line)
		if m == nil {
			other = append(other, line)
			continue
		}
		if strings.Contains(m[4], "too many errors") {
			continue
		}
		ln, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		e := BuildError{Line: ln, Col: col, Msg: m[4]}
		abs := m[1]
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, abs) // go prints ./main.go, sub/x.go, or ../../gomod/... when that is shorter
		}
		if rel, ok := under(root, abs); ok {
			e.File = rel
		} else {
			e.Outside = true
			e.File = filepath.ToSlash(abs)
			if rel, ok := under(modcache, abs); ok && modcache != "" {
				e.File = rel // module@version/file.go, no local paths in the results
			}
		}
		errs = append(errs, e)
	}
	return errs, other
}

// under gives path relative to dir as a slash path when path is inside dir
func under(dir, path string) (string, bool) {
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// GoProblems keeps the lines where the go command itself gave up (module graph, go.sum, go version), not its progress lines
func GoProblems(other []string) []string {
	var out []string
	for _, l := range other {
		if !strings.HasPrefix(l, "go: ") {
			continue // link errors like "function main is undeclared" have no position and are not about the upgrade
		}
		rest := strings.TrimPrefix(l, "go: ")
		if strings.HasPrefix(rest, "downloading ") || strings.HasPrefix(rest, "finding ") ||
			strings.HasPrefix(rest, "found ") || strings.HasPrefix(rest, "extracting ") ||
			strings.HasPrefix(rest, "added ") || strings.HasPrefix(rest, "upgraded ") {
			continue // progress
		}
		out = append(out, l)
	}
	return out
}

// statuses of a case
const (
	StatusMeasured   = "measured"       // built before and after, diff known
	StatusBaseline   = "baseline-fails" // the consumer does not build here even before the upgrade
	StatusNoChange   = "already-newer"  // the build list already has the new release
	StatusUnknown    = "unknown-diff"   // the dependency diff could not be made
	StatusUnresolved = "not-resolvable" // after the upgrade go could not even load the module graph
	StatusError      = "error"          // something else failed, see note
)

// Reason sorts the note of a case that was not measured into a few readable groups
func Reason(note string) string {
	switch {
	case strings.Contains(note, "replaced by"):
		return "go.mod replaces a module with a directory outside the zip" // multi module repos point at their siblings
	case strings.Contains(note, "build constraints exclude all Go files"):
		return "a package builds only with cgo or on another platform"
	case strings.Contains(note, "requires go >="):
		return "needs newer go"
	case strings.Contains(note, "no importable packages"):
		return "no importable packages"
	case strings.Contains(note, "undefined:"), strings.Contains(note, "cannot use"), strings.Contains(note, "could not import"):
		return "a release does not type-check"
	case note == "":
		return "no note"
	}
	return "other"
}

// Result is one measured case
type Result struct {
	Case
	Selected string        `json:"selected"` // version in the build list before the upgrade, the diff starts here
	Step     versions.Step `json:"step,omitempty"`
	Status   string        `json:"status"`
	Note     string        `json:"note,omitempty"`

	Refs     int `json:"refs"`      // places the consumer uses the dependency
	Raw      int `json:"raw"`       // incompatible changes in the diff, what a raw diff warns about
	Matched  int `json:"matched"`   // of those, the ones at least one reference hits
	HitLines int `json:"hit_lines"` // distinct file:line the matching reports

	Hits      []string     `json:"hits,omitempty"`   // file:line symbol, for reading the result by hand
	Errors    []BuildError `json:"errors,omitempty"` // compiler errors after the upgrade
	ErrLines  int          `json:"error_lines"`      // distinct file:line with an error in the consumer's own code
	Predicted int          `json:"predicted_lines"`  // error lines that are also hit lines
	Missed    []BuildError `json:"missed,omitempty"` // first error of each consumer error line no hit points at
	Outside   int          `json:"outside_errors"`   // errors in other modules of the build
	Moved     []string     `json:"moved,omitempty"`  // other modules the upgrade raised, module@old..new
}

// Broke is true when the consumer's own code stops compiling
func (r *Result) Broke() bool { return r.ErrLines > 0 }

// Flagged is true when the matching warns about this upgrade
func (r *Result) Flagged() bool { return r.HitLines > 0 }

// Score compares what the matching predicted with what the compiler said after the upgrade
func Score(rep *impact.Report, errs []BuildError) Result {
	r := Result{Refs: rep.Refs, Raw: rep.Breaking, Matched: rep.Breaking - len(rep.Unused), Step: rep.Step}
	hit := map[string]bool{}
	for _, h := range rep.Hits {
		k := fmt.Sprintf("%s:%d", h.File, h.Line)
		if !hit[k] {
			r.Hits = append(r.Hits, k+" "+h.Change.Symbol)
		}
		hit[k] = true
	}
	r.HitLines = len(hit)
	r.Errors = errs
	seen := map[string]bool{}
	for _, e := range errs {
		if e.Outside {
			r.Outside++
			continue
		}
		k := fmt.Sprintf("%s:%d", e.File, e.Line)
		if seen[k] {
			continue // several errors on one line are one broken line
		}
		seen[k] = true
		r.ErrLines++
		if hit[k] {
			r.Predicted++
		} else {
			r.Missed = append(r.Missed, e)
		}
	}
	return r
}

// Summary adds up the measured cases
type Summary struct {
	Cases     int            `json:"cases"`
	Consumers int            `json:"consumers"` // consumers with at least one measured case
	ByStatus  map[string]int `json:"by_status"`
	Reasons   map[string]int `json:"reasons"` // "status: reason" for the cases not measured
	Measured  int            `json:"measured"`

	RawChanges     int     `json:"raw_changes"`     // incompatible changes summed over measured cases
	MatchedChanges int     `json:"matched_changes"` // the ones a reference hits
	Reduction      float64 `json:"reduction"`       // 1 - matched / raw
	RawWarned      int     `json:"raw_warned"`      // upgrades a raw diff warns about
	MatchWarned    int     `json:"match_warned"`    // upgrades the matching warns about

	Broke       int `json:"broke"`        // upgrades whose consumer code stopped compiling
	BrokeCaught int `json:"broke_caught"` // of those, flagged by the matching
	BrokeMissed int `json:"broke_missed"` // of those, not flagged
	BrokeRaw    int `json:"broke_raw"`    // of those, flagged by the raw diff
	OnlyOutside int `json:"only_outside"` // build failed in another module only, no error in the consumer's own files

	Failed       int `json:"failed"`        // upgrades whose build failed anywhere, own code or another module
	FailedMissed int `json:"failed_missed"` // of those, not flagged by the matching

	ErrLines       int `json:"error_lines"`
	PredictedLines int `json:"predicted_lines"`
	MissedLines    int `json:"missed_lines"`
	FlaggedNoBreak int `json:"flagged_no_break"` // flagged upgrades that still compiled
}

// Tally sums results, only measured cases count towards the numbers
func Tally(rs []Result) Summary {
	s := Summary{Cases: len(rs), ByStatus: map[string]int{}, Reasons: map[string]int{}}
	cons := map[string]bool{}
	for i := range rs {
		r := &rs[i]
		s.ByStatus[r.Status]++
		if r.Status != StatusMeasured {
			s.Reasons[r.Status+": "+Reason(r.Note)]++
			continue
		}
		s.Measured++
		cons[r.Consumer] = true
		s.RawChanges += r.Raw
		s.MatchedChanges += r.Matched
		if r.Raw > 0 {
			s.RawWarned++
		}
		if r.Flagged() {
			s.MatchWarned++
		}
		switch {
		case r.Broke():
			s.Broke++
			if r.Flagged() {
				s.BrokeCaught++
			} else {
				s.BrokeMissed++
			}
			if r.Raw > 0 {
				s.BrokeRaw++
			}
		case r.Outside > 0:
			s.OnlyOutside++
		}
		if r.Broke() || r.Outside > 0 {
			s.Failed++
			if !r.Flagged() {
				s.FailedMissed++
			}
		}
		if r.Flagged() && !r.Broke() {
			s.FlaggedNoBreak++
		}
		s.ErrLines += r.ErrLines
		s.PredictedLines += r.Predicted
		s.MissedLines += len(r.Missed)
	}
	s.Consumers = len(cons)
	if s.RawChanges > 0 {
		s.Reduction = 1 - float64(s.MatchedChanges)/float64(s.RawChanges)
	}
	return s
}
