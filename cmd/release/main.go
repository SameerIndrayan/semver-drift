// Command release checks a tag against CHANGELOG.md and the extension manifest
// and writes the release files: three binary archives, the extension zip, SHA256SUMS, notes.md.
//
//	go run ./cmd/release -tag v1.0.0 -out dist
package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// target is one os and arch pair a binary is built for
type target struct{ GOOS, GOARCH string }

// the three the release page offers, the issue asks for exactly these
var targets = []target{{"linux", "amd64"}, {"darwin", "arm64"}, {"windows", "amd64"}}

// build compiles ./cmd/semver-drift for t into out, swapped in tests
var build = goBuild

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fl := flag.NewFlagSet("release", flag.ContinueOnError)
	fl.SetOutput(stderr)
	tag := fl.String("tag", "", "git tag to release, like v1.0.0 (required)")
	out := fl.String("out", "dist", "directory for the release files, emptied first")
	root := fl.String("root", ".", "repository root")
	if err := fl.Parse(args); err != nil {
		return 2
	}
	if *tag == "" || fl.NArg() != 0 {
		fl.Usage()
		return 2
	}
	files, err := release(*root, *tag, *out)
	if err != nil {
		fmt.Fprintln(stderr, "release:", err)
		return 1
	}
	for _, f := range files {
		fmt.Fprintln(stdout, filepath.Join(*out, f))
	}
	return 0
}

var tagRe = regexp.MustCompile(`^v(\d+\.\d+\.\d+)$`) // plain releases only, no pre-release tags

// release checks the tag and writes every file, returning their names
func release(root, tag, out string) ([]string, error) {
	m := tagRe.FindStringSubmatch(tag)
	if m == nil {
		return nil, fmt.Errorf("tag %q is not vMAJOR.MINOR.PATCH", tag)
	}
	ver := m[1]
	cl, err := os.ReadFile(filepath.Join(root, "CHANGELOG.md"))
	if err != nil {
		return nil, err
	}
	newest, date, err := newestRelease(string(cl))
	if err != nil {
		return nil, err
	}
	if newest != ver { // the changelog entry has to match the tag
		return nil, fmt.Errorf("tag %s but the newest CHANGELOG.md heading is [%s]", tag, newest)
	}
	mv, err := manifestVersion(filepath.Join(root, "extension", "manifest.json"))
	if err != nil {
		return nil, err
	}
	if mv != ver { // the zipped extension says its own version in chrome
		return nil, fmt.Errorf("tag %s but extension/manifest.json says %s", tag, mv)
	}
	notes := sectionOf(string(cl), ver)
	if notes == "" {
		return nil, fmt.Errorf("CHANGELOG.md section [%s] is empty", ver)
	}
	mtime, err := time.Parse("2006-01-02", date) // archive entries get the release date so reruns match
	if err != nil {
		return nil, err
	}

	if err := os.RemoveAll(out); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "semver-drift-release")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)

	var names []string
	docs := []string{"LICENSE", "README.md", "CHANGELOG.md"} // shipped next to every binary
	for _, t := range targets {
		bin := "semver-drift"
		if t.GOOS == "windows" {
			bin += ".exe"
		}
		binPath := filepath.Join(tmp, t.GOOS+"_"+t.GOARCH, bin)
		if err := build(root, t, binPath); err != nil {
			return nil, fmt.Errorf("build %s/%s: %w", t.GOOS, t.GOARCH, err)
		}
		dir := fmt.Sprintf("semver-drift_%s_%s_%s", ver, t.GOOS, t.GOARCH) // folder inside the archive
		entries := []entry{{dir + "/" + bin, binPath, 0o755}}
		for _, d := range docs {
			entries = append(entries, entry{dir + "/" + d, filepath.Join(root, d), 0o644})
		}
		name := dir + ".tar.gz"
		if t.GOOS == "windows" { // zip opens without extra tools on windows
			name = dir + ".zip"
			err = writeZip(filepath.Join(out, name), entries, mtime)
		} else {
			err = writeTarGz(filepath.Join(out, name), entries, mtime)
		}
		if err != nil {
			return nil, err
		}
		names = append(names, name)
	}

	ext, err := extensionEntries(filepath.Join(root, "extension"))
	if err != nil {
		return nil, err
	}
	extName := "semver-drift-extension_" + ver + ".zip"
	if err := writeZip(filepath.Join(out, extName), ext, mtime); err != nil {
		return nil, err
	}
	names = append(names, extName)

	sums, err := checksums(out, names)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(out, "SHA256SUMS"), []byte(sums), 0o644); err != nil {
		return nil, err
	}
	names = append(names, "SHA256SUMS")
	if err := os.WriteFile(filepath.Join(out, "notes.md"), []byte(notes), 0o644); err != nil {
		return nil, err
	}
	names = append(names, "notes.md")
	return names, nil
}

func goBuild(root string, t target, out string) error {
	cmd := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", out, "./cmd/semver-drift")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS="+t.GOOS, "GOARCH="+t.GOARCH, "CGO_ENABLED=0") // pure go so cross builds work from one runner
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

var headingRe = regexp.MustCompile(`(?m)^## \[(\d+\.\d+\.\d+)\] - (\d{4}-\d{2}-\d{2})$`)

// newestRelease is the first dated version heading, unreleased is skipped
func newestRelease(changelog string) (ver, date string, err error) {
	m := headingRe.FindStringSubmatch(changelog)
	if m == nil {
		return "", "", errors.New("CHANGELOG.md has no ## [x.y.z] - yyyy-mm-dd heading")
	}
	return m[1], m[2], nil
}

// sectionOf returns the text under ## [ver] up to the next ## or the link lines
func sectionOf(changelog, ver string) string {
	lines := strings.Split(changelog, "\n")
	var out []string
	in := false
	for _, l := range lines {
		if strings.HasPrefix(l, "## [") {
			if in { // next version starts, done
				break
			}
			in = strings.HasPrefix(l, "## ["+ver+"]")
			continue
		}
		if in && strings.HasPrefix(l, "[") && strings.Contains(l, "]: http") { // link lines at the bottom
			break
		}
		if in {
			out = append(out, l)
		}
	}
	s := strings.TrimSpace(strings.Join(out, "\n"))
	if s == "" {
		return ""
	}
	return s + "\n"
}

func manifestVersion(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var m struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return "", fmt.Errorf("%s: %w", path, err)
	}
	return m.Version, nil
}

// entry is one file in an archive: name inside, path on disk, mode
type entry struct {
	name, path string
	mode       fs.FileMode
}

// extensionEntries is manifest.json and src/, what chrome loads; tests and package.json stay out
func extensionEntries(dir string) ([]entry, error) {
	es := []entry{{"manifest.json", filepath.Join(dir, "manifest.json"), 0o644}}
	err := filepath.WalkDir(filepath.Join(dir, "src"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		es = append(es, entry{filepath.ToSlash(rel), p, 0o644})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(es, func(i, j int) bool { return es[i].name < es[j].name }) // same order on every machine
	return es, nil
}

func writeZip(path string, es []entry, mtime time.Time) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	for _, e := range es {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate, Modified: mtime}
		h.SetMode(e.mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		if err := copyFile(w, e.path); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return f.Close()
}

func writeTarGz(path string, es []entry, mtime time.Time) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range es {
		st, err := os.Stat(e.path)
		if err != nil {
			return err
		}
		h := &tar.Header{Name: e.name, Mode: int64(e.mode), Size: st.Size(), ModTime: mtime, Typeflag: tar.TypeReg, Format: tar.FormatPAX}
		if err := tw.WriteHeader(h); err != nil {
			return err
		}
		if err := copyFile(tw, e.path); err != nil {
			return err
		}
	}
	if err := tw.Close(); err != nil {
		return err
	}
	if err := gz.Close(); err != nil {
		return err
	}
	return f.Close()
}

func copyFile(w io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(w, f)
	return err
}

// checksums is the sha256sum -c format: hash, two spaces, name
func checksums(dir string, names []string) (string, error) {
	var b strings.Builder
	for _, n := range names {
		f, err := os.Open(filepath.Join(dir, n))
		if err != nil {
			return "", err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s  %s\n", hex.EncodeToString(h.Sum(nil)), n)
	}
	return b.String(), nil
}
