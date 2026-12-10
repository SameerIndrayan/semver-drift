package warnings

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestMoved(t *testing.T) {
	before := "example.com/c\nexample.com/dep v1.0.0\nexample.com/a v1.2.0\nexample.com/b v0.1.0\n"
	after := "go: downloading example.com/dep v1.1.0\nexample.com/c\nexample.com/dep v1.1.0\nexample.com/a v1.3.0\nexample.com/b v0.1.0\nexample.com/new v0.2.0\n"
	got := Moved(before, after, "example.com/dep")
	want := []string{"example.com/a@v1.2.0..v1.3.0", "example.com/new@none..v0.2.0"} // dep itself, unchanged b and the main module left out
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
}

func TestShort(t *testing.T) {
	in := "go: downloading a v1\n\nline one\nline two\nline three\nline four\n"
	if got := Short(in); got != "line one / line two / line three" {
		t.Errorf("got %q", got)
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
	if err := CopyTree(src, dst); err != nil {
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
	if err := CopyTree(src, filepath.Join(t.TempDir(), "w2")); err == nil {
		t.Error("symlink copied without error")
	}
}
