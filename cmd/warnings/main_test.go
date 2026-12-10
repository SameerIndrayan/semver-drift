package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/warnings"
)

func TestMoved(t *testing.T) {
	before := "example.com/c\nexample.com/dep v1.0.0\nexample.com/a v1.2.0\nexample.com/b v0.1.0\n"
	after := "go: downloading example.com/dep v1.1.0\nexample.com/c\nexample.com/dep v1.1.0\nexample.com/a v1.3.0\nexample.com/b v0.1.0\nexample.com/new v0.2.0\n"
	got := moved(before, after, "example.com/dep")
	want := []string{"example.com/a@v1.2.0..v1.3.0", "example.com/new@none..v0.2.0"} // dep itself, unchanged b and the main module left out
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestShort(t *testing.T) {
	in := "go: downloading a v1\n\nline one\nline two\nline three\nline four\n"
	if got := short(in); got != "line one / line two / line three" {
		t.Errorf("got %q", got)
	}
}

func TestKeyName(t *testing.T) {
	c := warnings.Case{Consumer: "github.com/x/y", Version: "v1.0.0", Bump: warnings.Bump{Module: "golang.org/x/sys", To: "v0.10.0"}}
	if got := keyName(c); got != "github.com_x_y=v1.0.0~golang.org_x_sys=v0.10.0" {
		t.Errorf("got %q", got) // one flat file name, no separators
	}
}

func TestCopyTree(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "go.mod"), []byte("module m\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "sub", "a.go"), []byte("package sub\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "work")
	if err := copyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dst, "sub", "a.go"))
	if err != nil || string(b) != "package sub\n" {
		t.Fatalf("copy: %q %v", b, err)
	}
	if err := os.WriteFile(filepath.Join(dst, "go.mod"), []byte("module m\ngo 1.21\n"), 0o644); err != nil {
		t.Errorf("copy is not writable: %v", err) // go mod edit has to change it
	}
	if err := os.Symlink("go.mod", filepath.Join(src, "link")); err != nil {
		t.Skip("no symlinks here")
	}
	if err := copyTree(src, filepath.Join(t.TempDir(), "w2")); err == nil {
		t.Error("symlink copied without error")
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
