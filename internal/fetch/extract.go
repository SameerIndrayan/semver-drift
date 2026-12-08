// Package fetch unpacks module source archives into an isolated directory.
// Archives come from the network and are treated as hostile: every entry is
// checked before anything is written, and the code inside is only ever read
// and type-checked, never built into a binary or run.
package fetch

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/mod/sumdb/dirhash"
)

// Limits bound what an archive may contain. The defaults follow the module
// proxy's own limits (500 MiB uncompressed in total).
type Limits struct {
	MaxFiles      int
	MaxTotalBytes int64
	MaxFileBytes  int64
}

// DefaultLimits are used when Extract is given a zero Limits.
var DefaultLimits = Limits{MaxFiles: 50_000, MaxTotalBytes: 500 << 20, MaxFileBytes: 100 << 20}

// ErrUnsafe wraps every rejection of an archive entry.
var ErrUnsafe = errors.New("unsafe module zip")

const doneMarker = ".semver-drift-complete"

// Result describes an extracted module.
type Result struct {
	Dir   string // directory holding the module root (contains go.mod)
	Hash  string // "h1:" dirhash of the zip, comparable with go.sum lines
	Files int
}

// Hash returns the "h1:" hash of a module zip: the SHA-256, base64-encoded,
// of a manifest listing the SHA-256 of every file. It is the value go.sum
// and the checksum database record, so it can be checked before any entry
// is extracted.
func Hash(zipFile string) (string, error) {
	h, err := dirhash.HashZip(zipFile, dirhash.Hash1)
	if err != nil {
		return "", fmt.Errorf("hash %s: %w", zipFile, err)
	}
	return h, nil
}

// Extract unpacks the module zip at zipFile, whose entries must all start
// with "modpath@version/", into destDir/modpath@version. An extraction that
// already completed is reused. A module without a go.mod file (published
// before modules existed) gets a one-line synthetic go.mod so that it can be
// loaded as a module.
func Extract(zipFile, modPath, version, destDir string, lim Limits) (Result, error) {
	if lim == (Limits{}) {
		lim = DefaultLimits
	}
	hash, err := Hash(zipFile)
	if err != nil {
		return Result{}, err
	}
	prefix := modPath + "@" + version + "/"
	dir := filepath.Join(destDir, filepath.FromSlash(modPath+"@"+version))
	if _, err := os.Stat(filepath.Join(dir, doneMarker)); err == nil {
		n, _ := countFiles(dir)
		return Result{Dir: dir, Hash: hash, Files: n}, nil
	}

	zr, err := zip.OpenReader(zipFile)
	if err != nil {
		return Result{}, fmt.Errorf("%w: %v", ErrUnsafe, err)
	}
	defer zr.Close()
	if err := check(zr.File, prefix, lim); err != nil {
		return Result{}, err
	}

	// Write into a temporary sibling and rename at the end, so a crash never
	// leaves a half-written tree that looks complete.
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return Result{}, err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(dir), ".extract-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmp)

	var total int64
	files := 0
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, "/") {
			continue
		}
		rel := strings.TrimPrefix(f.Name, prefix)
		n, err := writeEntry(f, filepath.Join(tmp, filepath.FromSlash(rel)), lim.MaxFileBytes)
		if err != nil {
			return Result{}, err
		}
		total += n
		if total > lim.MaxTotalBytes {
			return Result{}, fmt.Errorf("%w: more than %d bytes uncompressed", ErrUnsafe, lim.MaxTotalBytes)
		}
		files++
	}
	if _, err := os.Stat(filepath.Join(tmp, "go.mod")); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module "+modPath+"\n"), 0o644); err != nil {
			return Result{}, err
		}
	}
	if err := os.WriteFile(filepath.Join(tmp, doneMarker), []byte(hash+"\n"), 0o644); err != nil {
		return Result{}, err
	}
	os.RemoveAll(dir)
	if err := os.Rename(tmp, dir); err != nil {
		return Result{}, err
	}
	return Result{Dir: dir, Hash: hash, Files: files}, nil
}

// check validates every entry name before any file is written.
func check(files []*zip.File, prefix string, lim Limits) error {
	if len(files) > lim.MaxFiles {
		return fmt.Errorf("%w: %d entries, limit %d", ErrUnsafe, len(files), lim.MaxFiles)
	}
	seen := map[string]bool{}
	for _, f := range files {
		name := f.Name
		if !strings.HasPrefix(name, prefix) {
			return fmt.Errorf("%w: entry %q outside %q", ErrUnsafe, name, prefix)
		}
		rel := strings.TrimPrefix(name, prefix)
		if strings.HasSuffix(rel, "/") {
			continue
		}
		if rel == "" || strings.Contains(rel, "\\") || strings.HasPrefix(rel, "/") || path.Clean(rel) != rel ||
			rel == ".." || strings.HasPrefix(rel, "../") {
			return fmt.Errorf("%w: bad path %q", ErrUnsafe, name)
		}
		for _, elem := range strings.Split(rel, "/") {
			if elem == ".." || elem == "." {
				return fmt.Errorf("%w: bad path %q", ErrUnsafe, name)
			}
		}
		if mode := f.Mode(); mode&os.ModeSymlink != 0 || !mode.IsRegular() {
			return fmt.Errorf("%w: %q is not a regular file", ErrUnsafe, name)
		}
		if f.UncompressedSize64 > uint64(lim.MaxFileBytes) {
			return fmt.Errorf("%w: %q declares %d bytes", ErrUnsafe, name, f.UncompressedSize64)
		}
		// Case-folding duplicates would overwrite each other on macOS and
		// Windows file systems.
		key := strings.ToLower(rel)
		if seen[key] {
			return fmt.Errorf("%w: duplicate entry %q", ErrUnsafe, name)
		}
		seen[key] = true
	}
	return nil
}

// writeEntry copies one entry, counting real bytes rather than trusting the
// size in the header (a zip bomb can understate it).
func writeEntry(f *zip.File, dst string, maxBytes int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return 0, err
	}
	rc, err := f.Open()
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrUnsafe, err)
	}
	defer rc.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(rc, maxBytes+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return 0, fmt.Errorf("%w: %q: %v", ErrUnsafe, f.Name, err)
	}
	if n > maxBytes {
		return 0, fmt.Errorf("%w: %q larger than %d bytes", ErrUnsafe, f.Name, maxBytes)
	}
	return n, nil
}

func countFiles(dir string) (int, error) {
	n := 0
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() != doneMarker {
			n++
		}
		return err
	})
	return n, err
}
