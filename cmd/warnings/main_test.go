package main

import (
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/warnings"
)

func TestKeyName(t *testing.T) {
	c := warnings.Case{Consumer: "github.com/x/y", Version: "v1.0.0", Bump: warnings.Bump{Module: "golang.org/x/sys", To: "v0.10.0"}}
	if got := keyName(c); got != "github.com_x_y=v1.0.0~golang.org_x_sys=v0.10.0" {
		t.Errorf("got %q", got) // one flat file name, no separators
	}
}

func TestClean(t *testing.T) {
	m := &measurer{work: "/h/r/.cache/warnings/work", modcache: "/h/r/.cache/gomod", cache: "/h/r/.cache", home: "/h"}
	in := "go build: /h/r/.cache/warnings/work/c=v1/x.go:1:2: bad / /h/r/.cache/gomod/ex.com/d@v1.0.0/d.go:3:4: bad / /h/r/.cache/src/ex.com/e@v1/e.go:5:6: bad / open /h/b3/go.mod"
	want := "go build: c=v1/x.go:1:2: bad / ex.com/d@v1.0.0/d.go:3:4: bad / src/ex.com/e@v1/e.go:5:6: bad / open ~/b3/go.mod" // last one is a replace that climbs above the cache
	if got := m.clean(in); got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
