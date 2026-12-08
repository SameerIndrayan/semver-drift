package surface

import (
	"path/filepath"
	"testing"
)

func TestImportable(t *testing.T) {
	cases := map[string]bool{
		"example.com/m":                 true,
		"example.com/m/sub":             true,
		"example.com/m/internal":        false,
		"example.com/m/internal/x":      false,
		"example.com/m/a/internal/x":    false,
		"example.com/m/vendor/x":        false,
		"example.com/m/internalthing":   true,
		"example.com/mother":            false, // different module, shared prefix
		"example.com/m/testdata/golden": false,
	}
	for p, want := range cases {
		if got := Importable("example.com/m", p); got != want {
			t.Errorf("Importable(%s) = %v", p, got)
		}
	}
}

func TestLoadFixture(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "fixtures", "shapes", "v1.0.0")
	s, err := Load(dir, "example.com/shapes", "v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !s.OK() {
		t.Fatalf("errors: %v", s.Errors)
	}
	var paths []string
	for _, p := range s.Packages {
		paths = append(paths, p.Path())
	}
	// internal/calc is loaded but not part of the surface.
	if len(paths) != 2 || paths[0] != "example.com/shapes" || paths[1] != "example.com/shapes/units" {
		t.Fatalf("packages = %v", paths)
	}
	scope := s.Packages[0].Scope()
	for _, name := range []string{"Shape", "Rect", "Circle", "Scale", "Legacy", "Version"} {
		if scope.Lookup(name) == nil {
			t.Errorf("%s missing from surface", name)
		}
	}
}

func TestLoadBrokenReleaseHasErrors(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "fixtures", "broken")
	s, err := Load(dir, "example.com/broken", "v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if s.OK() || len(s.Errors) == 0 {
		t.Fatalf("broken module loaded as OK: %+v", s)
	}
}
