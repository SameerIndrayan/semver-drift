package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/eval"
	"github.com/SameerIndrayan/semver-drift/internal/impact"
	"github.com/SameerIndrayan/semver-drift/internal/usage"
	"github.com/SameerIndrayan/semver-drift/internal/warnings"
	"golang.org/x/mod/semver"
)

// base is a consumer built once before any upgrade, every upgrade starts from a copy of it
type base struct {
	once  sync.Once
	dir   string
	list  map[string]string // go list -m all, module to selected version
	use   *usage.Result
	spans eval.SpanFunc // statement ends in the consumer files, go get does not touch them
	err   string        // why the consumer does not build here, empty when it does
}

type measurer struct {
	a     *analyze.Analyzer
	root  string // temp dir of this run, removed at the end
	kept  string // one result file per upgrade so a rerun skips finished ones
	fresh bool

	modcache string // go env GOMODCACHE, errors in dependencies are shown relative to it
	cache    string // absolute cache dir, cut from notes
	home     string // home dir, shown as ~

	mu    sync.Mutex
	bases map[string]*base
}

// clean cuts local directories out of a note, the results are committed
func (m *measurer) clean(s string) string {
	sep := string(filepath.Separator)
	for _, p := range []string{m.root, m.modcache, m.cache} {
		if p != "" {
			s = strings.ReplaceAll(s, p+sep, "")
		}
	}
	if m.home != "" {
		s = strings.ReplaceAll(s, m.home+sep, "~"+sep)
	}
	return s
}

func keyName(u eval.Upgrade) string {
	return strings.NewReplacer("/", "_", "@", "=", "+", "~").Replace(u.ID())
}

// measure runs one upgrade, a kept result is reused unless it ended in an error
func (m *measurer) measure(ctx context.Context, u eval.Upgrade) eval.Result {
	file := filepath.Join(m.kept, keyName(u)+".json")
	if !m.fresh {
		if b, err := os.ReadFile(file); err == nil {
			var r eval.Result
			if json.Unmarshal(b, &r) == nil && sameUpgrade(r.Upgrade, u) && r.Status != eval.StatusError {
				return r
			}
		}
	}
	r := m.measureNow(ctx, u)
	r.Upgrade = u
	r.Note = m.clean(r.Note)
	if r.Status != eval.StatusError && ctx.Err() == nil {
		if err := os.MkdirAll(m.kept, 0o755); err == nil {
			if b, err := json.MarshalIndent(r, "", " "); err == nil {
				os.WriteFile(file, b, 0o644) // best effort, a lost file only means the upgrade is measured again
			}
		}
	}
	return r
}

func sameUpgrade(a, b eval.Upgrade) bool {
	return a.ID() == b.ID() && a.From == b.From && strings.Join(a.Candidates, " ") == strings.Join(b.Candidates, " ")
}

// baseline downloads the consumer once, builds it and loads its usage
func (m *measurer) baseline(ctx context.Context, u eval.Upgrade) *base {
	key := u.Consumer + "@" + u.Version
	m.mu.Lock()
	b := m.bases[key]
	if b == nil {
		b = &base{}
		m.bases[key] = b
	}
	m.mu.Unlock()
	b.once.Do(func() {
		src, err := m.a.Source(ctx, u.Consumer, u.Version)
		if err != nil {
			b.err = "download consumer: " + err.Error()
			return
		}
		b.dir = filepath.Join(m.root, "base", keyName(eval.Upgrade{Consumer: u.Consumer, Version: u.Version}))
		if err := warnings.CopyTree(src, b.dir); err != nil {
			b.err = "copy: " + err.Error()
			return
		}
		if out, err := warnings.GoCmd(ctx, b.dir, "build", "-gcflags=-e", "./..."); err != nil {
			errs, other := warnings.ParseBuild(out, b.dir, m.modcache)
			if len(errs) > 0 || len(warnings.GoProblems(other)) > 0 {
				b.err = "go build: " + warnings.Short(out)
				return
			}
			// only link errors, every package compiled, which is all this checks
		}
		list, err := warnings.GoCmd(ctx, b.dir, "list", "-m", "all")
		if err != nil {
			b.err = "go list -m all: " + warnings.Short(list)
			return
		}
		b.list = listM(list)
		b.spans = eval.Spans(b.dir)
		if b.use, err = usage.Load(b.dir, usage.Options{Env: warnings.BuildEnv}); err != nil {
			b.err = "usage: " + err.Error()
		}
	})
	return b
}

// measureNow runs one upgrade step by step, each step can end it with a status
func (m *measurer) measureNow(ctx context.Context, u eval.Upgrade) eval.Result {
	b := m.baseline(ctx, u)
	if b.err != "" {
		return baselineFailed(b.err)
	}
	selected := b.list[u.Module]
	try := newer(u.Candidates, selected)
	if len(try) == 0 {
		r := result(eval.StatusNoChange, "build list has %s, candidates %s", selected, strings.Join(u.Candidates, " "))
		r.Selected = selected
		return r
	}

	dir, err := os.MkdirTemp(m.root, "up-")
	if err != nil {
		return result(eval.StatusError, "temp dir: %v", err)
	}
	defer os.RemoveAll(dir)
	to, refused, err := upgrade(ctx, b.dir, dir, u.Module, try)
	if err != nil {
		return result(eval.StatusError, "copy: %v", err)
	}
	if to == "" {
		r := result(eval.StatusNoTarget, "go get refused every candidate: %s", strings.Join(refused, " / "))
		r.Selected = selected
		return r
	}
	var moved []string
	at := func(r eval.Result) eval.Result { // every later status says where the upgrade got to
		r.Selected, r.To, r.Moved = selected, to, moved
		return r
	}
	afterOut, err := warnings.GoCmd(ctx, dir, "list", "-m", "all")
	if err != nil {
		return at(result(eval.StatusUnresolved, "go list -m all: %s", warnings.Short(afterOut)))
	}

	mvs := moves(b.list, listM(afterOut), b.use.Module)
	refs := map[string]int{}
	for _, ref := range b.use.Refs {
		refs[ref.Module]++
	}
	var reps []*impact.Report
	for i, mv := range mvs {
		if !mv.needsDiff(refs) {
			continue
		}
		d, _, err := m.a.Diff(ctx, mv.mod, mv.old, mv.now)
		if err != nil {
			return result(eval.StatusError, "diff %s: %v", mv.mod, err)
		}
		if d.Status == drift.StatusUnknown {
			moved = labels(mvs[:i+1]) // the moves up to the unknown one, as kept results have them
			return at(result(eval.StatusUnknown, "%s %s..%s: %s", mv.mod, mv.old, mv.now, warnings.Short(strings.Join(d.Errors, "\n"))))
		}
		reps = append(reps, impact.Build(b.use, d))
	}
	moved = labels(mvs)

	errs, problem := m.build(ctx, dir)
	if problem != "" {
		return at(result(eval.StatusUnresolved, "%s", problem))
	}
	r := at(eval.Score(reps, errs, b.spans))
	r.Status = eval.StatusMeasured
	if len(refused) > 0 {
		r.Note = "go get refused " + strings.Join(refused, " / ")
	}
	if len(b.use.Errors) > 0 {
		r.Note = strings.TrimPrefix(r.Note+"; usage: "+warnings.Short(strings.Join(b.use.Errors, "\n")), "; ")
	}
	return r
}

func result(status, format string, args ...any) eval.Result {
	return eval.Result{Status: status, Note: fmt.Sprintf(format, args...)}
}

// baselineFailed is the result when the consumer itself could not be set up
func baselineFailed(why string) eval.Result {
	status := eval.StatusBaseline // the consumer does not build here before any upgrade
	if strings.HasPrefix(why, "download") || strings.HasPrefix(why, "copy") {
		status = eval.StatusError // our side failed, a rerun may get further
	}
	return result(status, "%s", why)
}

// newer keeps the candidates above the version the build list already selects
func newer(candidates []string, selected string) []string {
	var out []string
	for _, v := range candidates {
		if semver.Compare(v, selected) > 0 {
			out = append(out, v)
		}
	}
	return out
}

// upgrade copies the base into dir and tries go get on each candidate newest first, the first one go get takes wins
func upgrade(ctx context.Context, base, dir, mod string, try []string) (to string, refused []string, err error) {
	for _, v := range try {
		os.RemoveAll(dir)
		if err := warnings.CopyTree(base, dir); err != nil {
			return "", refused, err
		}
		out, err := goGet(ctx, dir, mod+"@"+v)
		if err == nil {
			return v, refused, nil
		}
		refused = append(refused, v+": "+warnings.Short(out))
	}
	return "", refused, nil
}

// move is one module whose version go get changed in the build list
type move struct {
	mod, old, now string // old is none for a module new in the graph
}

func (v move) String() string { return v.mod + "@" + v.old + ".." + v.now }

// needsDiff says if the move can break a line of the consumers own code
func (v move) needsDiff(refs map[string]int) bool {
	if refs[v.mod] == 0 || v.old == "none" || v.now == "" {
		return false // a module the consumer does not reference cannot break a line of its own code
	}
	return semver.Compare(v.now, v.old) >= 0 // go get never lowers a module that is not the target, guard anyway
}

// moves lists the modules whose version differs between two build lists, sorted, the main module left out
func moves(before, after map[string]string, mainMod string) []move {
	var out []move
	for _, mod := range sortedKeys(after) {
		old, now := before[mod], after[mod]
		if old == now || mod == mainMod {
			continue
		}
		if old == "" {
			old = "none" // new in the graph
		}
		out = append(out, move{mod, old, now})
	}
	return out
}

func labels(mvs []move) []string {
	var out []string
	for _, mv := range mvs {
		out = append(out, mv.String())
	}
	return out
}

// build downloads the new build list and compiles dir, problem is set when go could not get as far as type errors
func (m *measurer) build(ctx context.Context, dir string) (errs []warnings.BuildError, problem string) {
	if out, err := warnings.GoCmd(ctx, dir, "mod", "download"); err != nil {
		return nil, "go mod download: " + warnings.Short(out)
	}
	out, buildErr := goRun(ctx, dir, []string{"GOPROXY=off"}, "build", "-gcflags=-e", "./...") // a removed package is an error at its import line, not a hunt for a newer module
	errs, other := warnings.ParseBuild(out, dir, m.modcache)
	if buildErr != nil && len(errs) == 0 && len(warnings.GoProblems(other)) > 0 {
		return nil, "go build: " + warnings.Short(strings.Join(warnings.GoProblems(other), "\n"))
	}
	return errs, ""
}
