package store

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

func breaking(mod, old, new string) *drift.Report {
	return &drift.Report{
		Module: mod, Old: old, New: new, Step: versions.Classify(old, new), Status: drift.StatusBreaking,
		Changes: []drift.Change{
			{Package: mod, Symbol: "Decode", Kind: drift.KindRemoved, Breaking: true, Message: "removed"},
			{Package: mod, Symbol: "Encode", Kind: drift.KindAdded, Message: "added"},
		},
		Counts: map[string]int{"removed": 1, "added": 1},
	}
}

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "reports"))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestPathEscapesCase(t *testing.T) {
	s := &Store{Dir: "/r"}
	// Worked out by hand from the proxy's escaping rule: every upper-case
	// letter becomes "!" plus its lower-case form.
	got, err := s.Path("github.com/BurntSushi/toml", "v1.3.2", "v1.4.0")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.FromSlash("/r/github.com/!burnt!sushi/toml/@pairs/v1.3.2..v1.4.0.json")
	if got != want {
		t.Errorf("Path = %s, want %s", got, want)
	}
	lower, _ := s.Path("github.com/burntsushi/toml", "v1.3.2", "v1.4.0")
	if lower == got {
		t.Error("paths that differ only in case share a file")
	}
	for _, bad := range [][3]string{
		{"github.com/x/y", "1.0", "v1.1.0"},
		{"../../etc", "v1.0.0", "v1.1.0"},
		{"", "v1.0.0", "v1.1.0"},
	} {
		if _, err := s.Path(bad[0], bad[1], bad[2]); err == nil {
			t.Errorf("Path(%q) accepted", bad)
		}
	}
}

func TestPutGetRoundTrip(t *testing.T) {
	s := open(t)
	r := breaking("example.com/m", "v1.0.0", "v1.1.0")
	ok, err := s.Put(r)
	if !ok || err != nil {
		t.Fatalf("Put = %v, %v", ok, err)
	}
	got, err := s.Get("example.com/m", "v1.0.0", "v1.1.0")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, r) {
		t.Errorf("round trip changed the report:\n got %+v\nwant %+v", got, r)
	}
	// Overwriting leaves no temporary files behind.
	if _, err := s.Put(r); err != nil {
		t.Fatal(err)
	}
	p, _ := s.Path("example.com/m", "v1.0.0", "v1.1.0")
	ents, _ := os.ReadDir(filepath.Dir(p))
	if len(ents) != 1 {
		t.Errorf("directory holds %d entries, want 1", len(ents))
	}
	if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != 0o644 {
		t.Errorf("file mode = %v, %v; want -rw-r--r--", fi.Mode(), err)
	}
}

func TestGetMissing(t *testing.T) {
	s := open(t)
	if _, err := s.Get("example.com/m", "v1.0.0", "v1.1.0"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestUnknownIsNotStored(t *testing.T) {
	s := open(t)
	good := breaking("example.com/m", "v1.0.0", "v1.1.0")
	s.Put(good)
	unk := &drift.Report{Module: "example.com/m", Old: "v1.0.0", New: "v1.1.0", Step: versions.StepMinor,
		Status: drift.StatusUnknown, Errors: []string{"v1.1.0: proxy returned 503"}}
	ok, err := s.Put(unk)
	if ok || err != nil {
		t.Fatalf("Put(unknown) = %v, %v; want false, nil", ok, err)
	}
	// The earlier good result survives a later outage.
	got, err := s.Get("example.com/m", "v1.0.0", "v1.1.0")
	if err != nil || got.Status != drift.StatusBreaking {
		t.Errorf("after unknown: %v, %v", got, err)
	}
}

func TestPutRefusesInconsistentReport(t *testing.T) {
	s := open(t)
	r := breaking("example.com/m", "v1.0.0", "v1.1.0")
	r.Status = drift.StatusCompatible // but it has an incompatible change
	if ok, err := s.Put(r); ok || err == nil {
		t.Errorf("Put = %v, %v; want refusal", ok, err)
	}
}

// Each case writes a damaged file where the pair's report belongs; Get
// must refuse it with ErrCorrupt so that the caller re-analyses.
func TestGetCorrupt(t *testing.T) {
	cases := map[string]func(good string) string{
		"empty":      func(string) string { return "" },
		"truncated":  func(g string) string { return g[:len(g)/2] },
		"not json":   func(string) string { return "<html>502 Bad Gateway</html>" },
		"old format": func(g string) string { return strings.Replace(g, `"format": 1`, `"format": 0`, 1) },
		"other pair": func(g string) string { return strings.ReplaceAll(g, "v1.1.0", "v1.2.0") },
		"key only edited": func(g string) string {
			return strings.Replace(g, `"key": "example.com/m@`, `"key": "example.com/n@`, 1)
		},
		"no report":       func(string) string { return `{"format": 1, "key": "example.com/m@v1.0.0..v1.1.0"}` },
		"wrong step":      func(g string) string { return strings.Replace(g, `"step": "minor"`, `"step": "patch"`, 1) },
		"unknown status":  func(g string) string { return strings.Replace(g, `"status": "breaking"`, `"status": "unknown"`, 1) },
		"verdict flipped": func(g string) string { return strings.Replace(g, `"status": "breaking"`, `"status": "compatible"`, 1) },
	}
	for name, damage := range cases {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			if _, err := s.Put(breaking("example.com/m", "v1.0.0", "v1.1.0")); err != nil {
				t.Fatal(err)
			}
			p, _ := s.Path("example.com/m", "v1.0.0", "v1.1.0")
			good, _ := os.ReadFile(p)
			bad := damage(string(good))
			if bad == string(good) {
				t.Fatal("damage left the file unchanged")
			}
			os.WriteFile(p, []byte(bad), 0o644)
			if _, err := s.Get("example.com/m", "v1.0.0", "v1.1.0"); !errors.Is(err, ErrCorrupt) {
				t.Errorf("err = %v, want ErrCorrupt", err)
			}
		})
	}
}

func TestRemove(t *testing.T) {
	s := open(t)
	s.Put(breaking("example.com/m", "v1.0.0", "v1.1.0"))
	if err := s.Remove("example.com/m", "v1.0.0", "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get("example.com/m", "v1.0.0", "v1.1.0"); !errors.Is(err, ErrNotFound) {
		t.Errorf("after Remove: %v", err)
	}
	if err := s.Remove("example.com/m", "v1.0.0", "v1.1.0"); err != nil {
		t.Errorf("second Remove: %v", err)
	}
}

func TestList(t *testing.T) {
	s := open(t)
	// put in an order that is neither file name order nor version order
	for _, v := range [][2]string{{"v1.10.0", "v1.11.0"}, {"v1.2.0", "v1.10.0"}, {"v1.2.0", "v1.3.0"}} {
		if _, err := s.Put(breaking("github.com/BurntSushi/toml", v[0], v[1])); err != nil {
			t.Fatal(err)
		}
	}
	s.Put(breaking("github.com/BurntSushi/toml/sub", "v1.0.0", "v1.1.0")) // nested module, own directory
	p, _ := s.Path("github.com/BurntSushi/toml", "v1.4.0", "v1.5.0")
	os.WriteFile(p, []byte("{not json"), 0o644)                                     // corrupt, skipped
	os.WriteFile(filepath.Join(filepath.Dir(p), ".tmp-123"), []byte("{"), 0o644)    // write in progress
	os.WriteFile(filepath.Join(filepath.Dir(p), "notes.json"), []byte("{}"), 0o644) // not a pair name

	got, err := s.List("github.com/BurntSushi/toml")
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, r := range got {
		keys = append(keys, Key(r.Module, r.Old, r.New))
	}
	// semver order by hand: v1.2.0 < v1.10.0, and for the same old v1.3.0 < v1.10.0
	want := []string{
		"github.com/BurntSushi/toml@v1.2.0..v1.3.0",
		"github.com/BurntSushi/toml@v1.2.0..v1.10.0",
		"github.com/BurntSushi/toml@v1.10.0..v1.11.0",
	}
	if !reflect.DeepEqual(keys, want) {
		t.Errorf("List = %v, want %v", keys, want)
	}
	// lower case is another module on the proxy and has nothing stored
	if got, err := s.List("github.com/burntsushi/toml"); err != nil || len(got) != 0 {
		t.Errorf("List(lower case) = %v, %v", got, err)
	}
	if _, err := s.List("../../etc"); err == nil {
		t.Error("List accepted a bad module path")
	}
}
