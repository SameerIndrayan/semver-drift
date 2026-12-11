package main

import (
	"reflect"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/eval"
)

func TestNewer(t *testing.T) {
	got := newer([]string{"v1.5.0", "v1.4.0", "v1.3.2", "v1.3.0"}, "v1.3.2")
	if want := []string{"v1.5.0", "v1.4.0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want) // the selected version itself is not an upgrade
	}
	if got := newer([]string{"v1.2.0"}, "v1.3.0"); got != nil {
		t.Errorf("got %v want nothing", got) // build list already past every candidate
	}
}

func TestMoves(t *testing.T) {
	before := map[string]string{"ex.com/app": "", "ex.com/a": "v1.0.0", "ex.com/b": "v1.2.0", "ex.com/c": "v0.3.0"}
	after := map[string]string{"ex.com/app": "", "ex.com/a": "v1.1.0", "ex.com/b": "v1.2.0", "ex.com/c": "v0.4.0", "ex.com/new": "v2.0.0"}
	got := labels(moves(before, after, "ex.com/app"))
	want := []string{"ex.com/a@v1.0.0..v1.1.0", "ex.com/c@v0.3.0..v0.4.0", "ex.com/new@none..v2.0.0"} // b did not move, the app is the main module
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestNeedsDiff(t *testing.T) {
	refs := map[string]int{"ex.com/a": 3, "ex.com/new": 1}
	for _, c := range []struct {
		mv   move
		want bool
	}{
		{move{"ex.com/a", "v1.0.0", "v1.1.0"}, true},
		{move{"ex.com/b", "v1.0.0", "v1.1.0"}, false}, // not referenced by the consumer
		{move{"ex.com/new", "none", "v2.0.0"}, false}, // new in the graph, nothing to diff against
		{move{"ex.com/a", "v1.1.0", "v1.0.0"}, false}, // a lowered module is never diffed
		{move{"ex.com/a", "v1.0.0", ""}, false},       // no version after
	} {
		if got := c.mv.needsDiff(refs); got != c.want {
			t.Errorf("%v: got %v want %v", c.mv, got, c.want)
		}
	}
}

func TestBaselineFailed(t *testing.T) {
	for why, want := range map[string]string{
		"download consumer: 404":    eval.StatusError,
		"copy: disk full":           eval.StatusError,
		"go build: x.go:1: oops":    eval.StatusBaseline,
		"go list -m all: no go.mod": eval.StatusBaseline,
	} {
		r := baselineFailed(why)
		if r.Status != want || r.Note != why {
			t.Errorf("%q: got %s %q want %s", why, r.Status, r.Note, want)
		}
	}
}
