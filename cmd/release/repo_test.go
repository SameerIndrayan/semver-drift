package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// the real repo: the tag the changelog names passes the checks
func TestRepoIsReleasable(t *testing.T) {
	fakeBuild(t)
	root := filepath.Join("..", "..")
	cl, err := os.ReadFile(filepath.Join(root, "CHANGELOG.md"))
	if err != nil {
		t.Fatal(err)
	}
	ver, _, err := newestRelease(string(cl))
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-tag", "v" + ver, "-out", filepath.Join(t.TempDir(), "dist"), "-root", root}, &stdout, &stderr); code != 0 {
		t.Fatalf("v%s not releasable: %s", ver, stderr.String())
	}
}

func TestReleaseWorkflow(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	wf := string(b)
	for _, s := range []string{
		"\n  push:\n    tags:\n      - \"v*\"", // runs on a pushed tag
		"go run ./cmd/release -tag \"$GITHUB_REF_NAME\" -out dist",
		"--notes-file dist/notes.md", // release text is the changelog entry
		"contents: write",            // needed to create the release
	} {
		if !strings.Contains(wf, s) {
			t.Errorf("release.yml has no %q", s)
		}
	}
}
