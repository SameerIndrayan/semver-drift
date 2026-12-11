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

func (m *measurer) measureNow(ctx context.Context, u eval.Upgrade) eval.Result {
	res := func(status, format string, args ...any) eval.Result {
		return eval.Result{Status: status, Note: fmt.Sprintf(format, args...)}
	}
	b := m.baseline(ctx, u)
	if b.err != "" {
		status := eval.StatusBaseline
		if strings.HasPrefix(b.err, "download") || strings.HasPrefix(b.err, "copy") {
			status = eval.StatusError
		}
		return res(status, "%s", b.err)
	}
	selected := b.list[u.Module]
	var try []string
	for _, v := range u.Candidates {
		if semver.Compare(v, selected) > 0 {
			try = append(try, v)
		}
	}
	if len(try) == 0 {
		r := res(eval.StatusNoChange, "build list has %s, candidates %s", selected, strings.Join(u.Candidates, " "))
		r.Selected = selected
		return r
	}

	dir, err := os.MkdirTemp(m.root, "up-")
	if err != nil {
		return res(eval.StatusError, "temp dir: %v", err)
	}
	defer os.RemoveAll(dir)
	var to string
	var refused []string
	for _, v := range try {
		os.RemoveAll(dir)
		if err := warnings.CopyTree(b.dir, dir); err != nil {
			return res(eval.StatusError, "copy: %v", err)
		}
		out, err := goGet(ctx, dir, u.Module+"@"+v)
		if err == nil {
			to = v
			break
		}
		refused = append(refused, v+": "+warnings.Short(out))
	}
	if to == "" {
		r := res(eval.StatusNoTarget, "go get refused every candidate: %s", strings.Join(refused, " / "))
		r.Selected = selected
		return r
	}
	afterOut, err := warnings.GoCmd(ctx, dir, "list", "-m", "all")
	if err != nil {
		r := res(eval.StatusUnresolved, "go list -m all: %s", warnings.Short(afterOut))
		r.Selected, r.To = selected, to
		return r
	}
	after := listM(afterOut)

	refs := map[string]int{}
	for _, ref := range b.use.Refs {
		refs[ref.Module]++
	}
	var reps []*impact.Report
	var moved []string
	for _, mod := range sortedKeys(after) {
		old, now := b.list[mod], after[mod]
		if old == now || mod == b.use.Module {
			continue
		}
		if old == "" {
			old = "none" // new in the graph
		}
		moved = append(moved, mod+"@"+old+".."+now)
		if refs[mod] == 0 || old == "none" || now == "" {
			continue // a module the consumer does not reference cannot break a line of its own code
		}
		if semver.Compare(now, old) < 0 {
			continue // go get never lowers a module that is not the target, guard anyway
		}
		d, _, err := m.a.Diff(ctx, mod, old, now)
		if err != nil {
			return res(eval.StatusError, "diff %s: %v", mod, err)
		}
		if d.Status == drift.StatusUnknown {
			r := res(eval.StatusUnknown, "%s %s..%s: %s", mod, old, now, warnings.Short(strings.Join(d.Errors, "\n")))
			r.Selected, r.To, r.Moved = selected, to, moved
			return r
		}
		reps = append(reps, impact.Build(b.use, d))
	}

	if out, err := warnings.GoCmd(ctx, dir, "mod", "download"); err != nil {
		r := res(eval.StatusUnresolved, "go mod download: %s", warnings.Short(out))
		r.Selected, r.To, r.Moved = selected, to, moved
		return r
	}
	out, buildErr := goRun(ctx, dir, []string{"GOPROXY=off"}, "build", "-gcflags=-e", "./...") // a removed package is an error at its import line, not a hunt for a newer module
	errs, other := warnings.ParseBuild(out, dir, m.modcache)
	if buildErr != nil && len(errs) == 0 && len(warnings.GoProblems(other)) > 0 {
		r := res(eval.StatusUnresolved, "go build: %s", warnings.Short(strings.Join(warnings.GoProblems(other), "\n")))
		r.Selected, r.To, r.Moved = selected, to, moved
		return r
	}
	r := eval.Score(reps, errs, b.spans)
	r.Status = eval.StatusMeasured
	r.Selected, r.To, r.Moved = selected, to, moved
	if len(refused) > 0 {
		r.Note = "go get refused " + strings.Join(refused, " / ")
	}
	if len(b.use.Errors) > 0 {
		r.Note = strings.TrimPrefix(r.Note+"; usage: "+warnings.Short(strings.Join(b.use.Errors, "\n")), "; ")
	}
	return r
}
