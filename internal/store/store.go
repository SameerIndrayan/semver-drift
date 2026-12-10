// Package store keeps the report of each analysed release pair on disk, so
// that the server and a long study can stop and start again without
// analysing the same pair twice.
//
// Each report is one JSON file. Its key is module@old..new and its path is
//
//	<dir>/<escaped module path>/@pairs/<old>..<new>.json
//
// where the module path and versions are case-escaped the way the module
// proxy does it (github.com/BurntSushi/toml -> github.com/!burnt!sushi/toml),
// so two modules that differ only in case never share a file on a
// case-insensitive file system.
//
// Only "compatible" and "breaking" reports are stored. An "unknown" report
// can come from a passing problem (the proxy or the checksum database was
// down, a dependency could not be downloaded during type-checking), so it
// is analysed again next time instead of being remembered.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// Format is the version of the file layout and of the analysis that
// produced it. A file with another format is treated like a missing one
// and re-analysed; raise it when a change to the analysis would give a
// different report for the same pair.
const Format = 1

// ErrNotFound means no report is stored for the pair.
var ErrNotFound = errors.New("no stored report")

// ErrCorrupt means a file exists for the pair but cannot be trusted: it is
// not valid JSON, has another format, belongs to another pair, or its
// verdict does not follow from its own change list.
var ErrCorrupt = errors.New("corrupt stored report")

// Store is a directory of reports. It is safe to use from several
// goroutines and several processes: every write goes to a temporary file
// that is renamed over the final name, so a reader sees either the old
// file or the new one, never half of one.
type Store struct {
	Dir string
}

// Open returns a store rooted at dir, creating the directory if needed.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{Dir: dir}, nil
}

// Key is the name of a pair, as used in logs and by the server.
func Key(mod, old, new string) string { return mod + "@" + old + ".." + new }

// file is what is written to disk.
type file struct {
	Format int           `json:"format"`
	Key    string        `json:"key"`
	Report *drift.Report `json:"report"`
}

// Path returns the file that holds the pair's report.
func (s *Store) Path(mod, old, new string) (string, error) {
	if !semver.IsValid(old) || !semver.IsValid(new) {
		return "", fmt.Errorf("store: versions must be semantic versions, got %q and %q", old, new)
	}
	em, err := module.EscapePath(mod)
	if err != nil {
		return "", fmt.Errorf("store: %w", err)
	}
	eo, err := module.EscapeVersion(old)
	if err != nil {
		return "", fmt.Errorf("store: %w", err)
	}
	en, err := module.EscapeVersion(new)
	if err != nil {
		return "", fmt.Errorf("store: %w", err)
	}
	return filepath.Join(s.Dir, filepath.FromSlash(em), "@pairs", eo+".."+en+".json"), nil
}

// Get returns the stored report for the pair. The error wraps ErrNotFound
// when there is none and ErrCorrupt when the file cannot be trusted; in
// both cases the caller should analyse the pair and Put the result.
func (s *Store) Get(mod, old, new string) (*drift.Report, error) {
	p, err := s.Path(mod, old, new)
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", Key(mod, old, new), ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w: %v", p, ErrCorrupt, err)
	}
	if err := check(&f, mod, old, new); err != nil {
		return nil, fmt.Errorf("%s: %w: %v", p, ErrCorrupt, err)
	}
	return f.Report, nil
}

// check rejects a file that does not describe the requested pair or whose
// verdict contradicts its changes. It cannot catch every edit, but it
// catches truncation, files copied to the wrong name and stale formats.
func check(f *file, mod, old, new string) error {
	r := f.Report
	switch {
	case f.Format != Format:
		return fmt.Errorf("format %d, want %d", f.Format, Format)
	case f.Key != Key(mod, old, new):
		return fmt.Errorf("key %q, want %q", f.Key, Key(mod, old, new))
	case r == nil:
		return errors.New("no report")
	case r.Module != mod || r.Old != old || r.New != new:
		return fmt.Errorf("report is for %s", Key(r.Module, r.Old, r.New))
	case r.Step != versions.Classify(old, new):
		return fmt.Errorf("step %q, want %q", r.Step, versions.Classify(old, new))
	case r.Status != drift.StatusCompatible && r.Status != drift.StatusBreaking:
		return fmt.Errorf("status %q is never stored", r.Status)
	case (r.Status == drift.StatusBreaking) != (len(r.Breaking()) > 0):
		return fmt.Errorf("status %q with %d incompatible changes", r.Status, len(r.Breaking()))
	}
	return nil
}

// Stored reports whether a report of this status is kept by Put.
func Stored(st drift.Status) bool {
	return st == drift.StatusCompatible || st == drift.StatusBreaking
}

// Put writes the report under its own module and versions. Unknown reports
// are not written (and any older file for the pair is left alone); Put
// returns false for them.
func (s *Store) Put(r *drift.Report) (bool, error) {
	if !Stored(r.Status) {
		return false, nil
	}
	f := file{Format: Format, Key: Key(r.Module, r.Old, r.New), Report: r}
	if err := check(&f, r.Module, r.Old, r.New); err != nil {
		return false, fmt.Errorf("store: refusing to write %s: %v", f.Key, err)
	}
	p, err := s.Path(r.Module, r.Old, r.New)
	if err != nil {
		return false, err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return false, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".tmp-*")
	if err != nil {
		return false, err
	}
	// CreateTemp makes the file private; reports are not secret.
	cerr := tmp.Chmod(0o644)
	_, werr := tmp.Write(append(b, '\n'))
	if err := errors.Join(cerr, werr, tmp.Sync(), tmp.Close()); err != nil {
		os.Remove(tmp.Name())
		return false, err
	}
	if err := os.Rename(tmp.Name(), p); err != nil {
		os.Remove(tmp.Name())
		return false, err
	}
	return true, nil
}

// Remove deletes the pair's file if there is one.
func (s *Store) Remove(mod, old, new string) error {
	p, err := s.Path(mod, old, new)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// List returns every report stored for mod that Get accepts, sorted by old
// then new version. files that are corrupt, half written or named like no
// pair are skipped, the same way Get treats them as a miss
func (s *Store) List(mod string) ([]*drift.Report, error) {
	em, err := module.EscapePath(mod)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}
	ents, err := os.ReadDir(filepath.Join(s.Dir, filepath.FromSlash(em), "@pairs"))
	if errors.Is(err, fs.ErrNotExist) {
		return []*drift.Report{}, nil // nothing analysed yet is an empty list not an error
	}
	if err != nil {
		return nil, err
	}
	out := []*drift.Report{}
	for _, e := range ents {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() {
			continue // .tmp-* files from a write in progress end up here
		}
		eo, en, ok := strings.Cut(name, "..")
		if !ok {
			continue
		}
		old, err1 := module.UnescapeVersion(eo)
		new, err2 := module.UnescapeVersion(en)
		if err1 != nil || err2 != nil {
			continue
		}
		r, err := s.Get(mod, old, new) // same checks as a single lookup
		if err != nil {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if c := semver.Compare(out[i].Old, out[j].Old); c != 0 {
			return c < 0
		}
		return semver.Compare(out[i].New, out[j].New) < 0
	})
	return out, nil
}
