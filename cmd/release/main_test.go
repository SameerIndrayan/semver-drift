package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const miniChangelog = `# Changelog

## [Unreleased]

## [1.0.0] - 2026-12-10

### Added

- one thing

## [0.1.0] - 2026-12-01

### Added

- first

[Unreleased]: https://example.com/compare/v1.0.0...HEAD
[1.0.0]: https://example.com/compare/v0.1.0...v1.0.0
[0.1.0]: https://example.com/releases/tag/v0.1.0
`

// miniRepo writes the files release reads, manifest at the given version
func miniRepo(t *testing.T, manifestVer string) string {
	root := t.TempDir()
	files := map[string]string{
		"CHANGELOG.md":                   miniChangelog,
		"LICENSE":                        "mit\n",
		"README.md":                      "# readme\n",
		"extension/manifest.json":        `{"manifest_version": 3, "version": "` + manifestVer + `"}`,
		"extension/package.json":         "{}",
		"extension/src/logic.js":         "export {}\n",
		"extension/src/sidepanel.html":   "<html></html>\n",
		"extension/test/logic.test.js":   "// not shipped\n",
		"extension/test/fixtures/a.json": "{}",
	}
	for name, body := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// fakeBuild writes a small file in place of a binary so tests do not compile three times
func fakeBuild(t *testing.T) {
	old := build
	build = func(root string, tg target, out string) error {
		os.MkdirAll(filepath.Dir(out), 0o755)
		return os.WriteFile(out, []byte("bin "+tg.GOOS+"/"+tg.GOARCH), 0o755)
	}
	t.Cleanup(func() { build = old })
}

func TestReleaseWritesFiles(t *testing.T) {
	fakeBuild(t)
	root := miniRepo(t, "1.0.0")
	out := filepath.Join(t.TempDir(), "dist")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-tag", "v1.0.0", "-out", out, "-root", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	want := []string{ // three targets, extension, sums, notes in that order
		"semver-drift_1.0.0_linux_amd64.tar.gz",
		"semver-drift_1.0.0_darwin_arm64.tar.gz",
		"semver-drift_1.0.0_windows_amd64.zip",
		"semver-drift-extension_1.0.0.zip",
		"SHA256SUMS",
		"notes.md",
	}
	var got []string
	for _, l := range strings.Split(strings.TrimSpace(stdout.String()), "\n") {
		got = append(got, filepath.Base(l))
	}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("files %v, want %v", got, want)
	}

	tgz := readTarGz(t, filepath.Join(out, want[0]))
	dir := "semver-drift_1.0.0_linux_amd64/"
	if tgz[dir+"semver-drift"].body != "bin linux/amd64" || tgz[dir+"semver-drift"].mode != 0o755 { // binary keeps the x bit
		t.Errorf("linux binary entry %+v", tgz[dir+"semver-drift"])
	}
	if tgz[dir+"LICENSE"].body != "mit\n" || tgz[dir+"CHANGELOG.md"].body != miniChangelog || len(tgz) != 4 {
		t.Errorf("linux archive has %d entries", len(tgz))
	}

	win := readZip(t, filepath.Join(out, want[2]))
	if win["semver-drift_1.0.0_windows_amd64/semver-drift.exe"] != "bin windows/amd64" || len(win) != 4 { // .exe only on windows
		t.Errorf("windows zip %v", keys(win))
	}

	ext := readZip(t, filepath.Join(out, want[3]))
	if k := strings.Join(keys(ext), ","); k != "manifest.json,src/logic.js,src/sidepanel.html" { // tests and package.json left out
		t.Errorf("extension zip has %s", k)
	}

	notes, _ := os.ReadFile(filepath.Join(out, "notes.md"))
	if string(notes) != "### Added\n\n- one thing\n" { // only the 1.0.0 section, trimmed
		t.Errorf("notes %q", notes)
	}

	sums, _ := os.ReadFile(filepath.Join(out, "SHA256SUMS"))
	lines := strings.Split(strings.TrimSpace(string(sums)), "\n")
	if len(lines) != 4 { // every attached archive, not the sums file or the notes
		t.Fatalf("%d sum lines", len(lines))
	}
	if !regexp.MustCompile(`^[0-9a-f]{64}  semver-drift_1\.0\.0_linux_amd64\.tar\.gz$`).MatchString(lines[0]) {
		t.Errorf("sum line %q", lines[0])
	}
}

func TestReleaseRefusesMismatch(t *testing.T) {
	fakeBuild(t)
	cases := []struct{ tag, manifest, want string }{
		{"v0.1.0", "1.0.0", "newest CHANGELOG.md heading is [1.0.0]"}, // an older tag is refused
		{"v1.1.0", "1.0.0", "newest CHANGELOG.md heading is [1.0.0]"}, // no entry for the tag yet
		{"v1.0.0", "0.2.0", "extension/manifest.json says 0.2.0"},
		{"1.0.0", "1.0.0", "is not vMAJOR.MINOR.PATCH"}, // the v is part of a go tag
		{"v1.0.0-rc.1", "1.0.0", "is not vMAJOR.MINOR.PATCH"},
	}
	for _, c := range cases {
		root := miniRepo(t, c.manifest)
		out := filepath.Join(t.TempDir(), "dist")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-tag", c.tag, "-out", out, "-root", root}, &stdout, &stderr); code != 1 {
			t.Errorf("%s: exit %d, want 1", c.tag, code)
		}
		if !strings.Contains(stderr.String(), c.want) {
			t.Errorf("%s: stderr %q, want %q", c.tag, stderr.String(), c.want)
		}
		if _, err := os.Stat(out); err == nil { // nothing written when the checks fail
			t.Errorf("%s: out dir was created", c.tag)
		}
	}
}

func TestSectionOf(t *testing.T) {
	if got := sectionOf(miniChangelog, "0.1.0"); got != "### Added\n\n- first\n" { // last section stops at the link lines
		t.Errorf("0.1.0 section %q", got)
	}
	if got := sectionOf(miniChangelog, "Unreleased"); got != "" { // empty one gives nothing
		t.Errorf("unreleased %q", got)
	}
	if got := sectionOf(miniChangelog, "2.0.0"); got != "" {
		t.Errorf("missing version %q", got)
	}
	v, d, err := newestRelease(miniChangelog)
	if err != nil || v != "1.0.0" || d != "2026-12-10" { // skips the undated unreleased heading
		t.Errorf("newest %s %s %v", v, d, err)
	}
}

func TestChecksums(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "abc"), []byte("abc"), 0o644)
	got, err := checksums(dir, []string{"abc"})
	if err != nil {
		t.Fatal(err)
	}
	// sha256 of "abc" is the fips 180-2 test vector
	if got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad  abc\n" {
		t.Errorf("got %q", got)
	}
}

type tarFile struct {
	body string
	mode int64
}

func readTarGz(t *testing.T, path string) map[string]tarFile {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]tarFile{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(tr)
		out[h.Name] = tarFile{string(b), h.Mode}
	}
}

func readZip(t *testing.T, path string) map[string]string {
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func keys(m map[string]string) []string {
	var k []string
	for n := range m {
		k = append(k, n)
	}
	sort.Strings(k)
	return k
}
