package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// changelogVersions returns the version headings in file order, unreleased included
func changelogVersions(text string) []string {
	var out []string
	for _, m := range regexp.MustCompile(`(?m)^## \[([^\]]+)\]`).FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

func TestChangelogHeadings(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(b)
	got := changelogVersions(text)
	if len(got) < 2 || got[0] != "Unreleased" { // unreleased first then at least one release
		t.Fatalf("headings %v, want Unreleased then a version", got)
	}
	if got[1] != version { // newest release is what the binary says
		t.Errorf("newest changelog version %s, cli says %s", got[1], version)
	}
	dated := regexp.MustCompile(`(?m)^## \[\d+\.\d+\.\d+\] - \d{4}-\d{2}-\d{2}$`) // keep a changelog date form
	if n := len(dated.FindAllString(text, -1)); n != len(got)-1 {
		t.Errorf("%d dated version headings, want %d", n, len(got)-1)
	}
	for _, v := range got { // every heading needs its link at the bottom
		if !strings.Contains(text, "\n["+v+"]: https://github.com/SameerIndrayan/semver-drift/") {
			t.Errorf("no link line for [%s]", v)
		}
	}
}

func TestChangelogVersionsHelper(t *testing.T) {
	text := "# Changelog\n\n## [Unreleased]\n\n## [0.2.0] - 2026-01-02\n\n### Added\n\n## [0.1.0] - 2026-01-01\n"
	got := strings.Join(changelogVersions(text), ",")
	if got != "Unreleased,0.2.0,0.1.0" { // worked by hand from the three headings above, ### ignored
		t.Errorf("got %s", got)
	}
}

func TestVersionCommand(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"version"}, &out, &errb); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if out.String() != "semver-drift v0.1.0\n" {
		t.Errorf("got %q", out.String())
	}
}

func TestReadmeCIBadge(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	badge := "[![CI](https://github.com/SameerIndrayan/semver-drift/actions/workflows/ci.yml/badge.svg)](https://github.com/SameerIndrayan/semver-drift/actions/workflows/ci.yml)"
	head := strings.SplitN(string(readme), "\n## ", 2)[0] // badge belongs above the first section
	if !strings.Contains(head, badge) {
		t.Error("readme top has no ci badge for ci.yml")
	}
	ci, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err) // the badge would point at nothing
	}
	for _, ev := range []string{"\n  push:", "\n  pull_request:"} { // workflow runs on both events
		if !strings.Contains(string(ci), ev) {
			t.Errorf("ci.yml does not run on%s", strings.TrimSuffix(ev, ":"))
		}
	}
}
