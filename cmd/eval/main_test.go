package main

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/eval"
)

func TestListM(t *testing.T) {
	in := "go: downloading ex.com/a v1.0.0\nex.com/app\nex.com/a v1.2.0\nex.com/r v1.0.0 => ex.com/fork v1.0.1\nex.com/l v0.1.0 => ../l\n"
	want := map[string]string{"ex.com/app": "", "ex.com/a": "v1.2.0", "ex.com/r": "v1.0.0", "ex.com/l": "v0.1.0"} // replaced ones keep the build list version
	if got := listM(in); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestKeyName(t *testing.T) {
	u := eval.Upgrade{Consumer: "github.com/x/y", Version: "v1.0.0", Module: "golang.org/x/sys"}
	if got := keyName(u); got != "github.com_x_y=v1.0.0~golang.org_x_sys" {
		t.Errorf("got %q", got) // one flat file name, no separators
	}
}

func TestSameUpgrade(t *testing.T) {
	a := eval.Upgrade{Consumer: "c", Version: "v1.0.0", Module: "d", From: "v1.0.0", Candidates: []string{"v1.2.0", "v1.1.0"}}
	b := a
	b.Candidates = []string{"v1.3.0", "v1.2.0"}
	if !sameUpgrade(a, a) || sameUpgrade(a, b) {
		t.Error("a kept result must only be reused for the same candidate list") // a new release means measure again
	}
}

func TestClean(t *testing.T) {
	m := &measurer{root: "/h/r/.cache/eval/tmp/run-1", modcache: "/h/r/.cache/gomod", cache: "/h/r/.cache", home: "/h"}
	in := "go build: /h/r/.cache/eval/tmp/run-1/base/c/x.go:1:2: bad / /h/r/.cache/gomod/ex.com/d@v1.0.0/d.go:3:4: bad / open /h/b3/go.mod"
	want := "go build: base/c/x.go:1:2: bad / ex.com/d@v1.0.0/d.go:3:4: bad / open ~/b3/go.mod"
	if got := m.clean(in); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

type mods map[string]string

func (m mods) GoMod(_ context.Context, path, version string) ([]byte, error) {
	s, ok := m[path+"@"+version]
	if !ok {
		return nil, errors.New("not found")
	}
	return []byte(s), nil
}

func TestBuildable(t *testing.T) {
	src := mods{
		"ex.com/d@v1.4.0": "module ex.com/d\n\ngo 1.24\n", // needs a newer go than 1.23.4
		"ex.com/d@v1.3.0": "module ex.com/d\n\ngo 1.23.0\n",
		"ex.com/d@v1.2.0": "module ex.com/d\n", // no go line counts as old enough
		"ex.com/d@v1.1.0": "module ex.com/d\n\ngo 1.20\n",
	}
	got := buildable(context.Background(), src, "ex.com/d", []string{"v1.4.0", "v1.3.0", "v1.2.5", "v1.2.0", "v1.1.0"}, "1.23.4", 2)
	if want := []string{"v1.3.0", "v1.2.0"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want) // v1.2.5 has no go.mod here, left out
	}
}
