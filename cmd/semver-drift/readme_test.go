package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// readmeArchitecture returns the mermaid block and the package table of the readme architecture section
func readmeArchitecture(t *testing.T, readme string) (diagram, table string) {
	t.Helper()
	start := strings.Index(readme, "## Architecture") // section start
	if start < 0 {
		t.Fatal("readme has no ## Architecture section")
	}
	sec := readme[start:]
	if end := strings.Index(sec[3:], "\n## "); end >= 0 {
		sec = sec[:end+3] // cut at the next top level heading
	}
	m := regexp.MustCompile("(?s)```mermaid\n(.*?)```").FindStringSubmatch(sec)
	if m == nil {
		t.Fatal("architecture section has no mermaid block")
	}
	var rows []string
	for _, line := range strings.Split(sec, "\n") {
		if strings.HasPrefix(line, "| `") { // table rows start with a code span
			rows = append(rows, line)
		}
	}
	return m[1], strings.Join(rows, "\n")
}

// mermaidNames are the first words of the node labels, like drift in DR[drift<br/>apidiff]
func mermaidNames(diagram string) map[string]bool {
	names := map[string]bool{}
	for _, m := range regexp.MustCompile(`\w+\[([a-z]+)<br/>`).FindAllStringSubmatch(diagram, -1) {
		names[m[1]] = true
	}
	return names
}

func TestReadmeArchitectureListsEveryInternalPackage(t *testing.T) {
	readme, err := os.ReadFile(filepath.Join("..", "..", "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	diagram, table := readmeArchitecture(t, string(readme))
	nodes := mermaidNames(diagram)
	dirs, err := os.ReadDir(filepath.Join("..", "..", "internal"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		n++
		if !nodes[d.Name()] {
			t.Errorf("internal/%s has no node in the readme mermaid diagram", d.Name())
		}
		if !strings.Contains(table, "| `internal/"+d.Name()+"` |") {
			t.Errorf("internal/%s has no row in the readme package table", d.Name())
		}
	}
	if n < 19 { // 19 packages on 2026-12-10, guards against reading the wrong dir
		t.Errorf("found %d internal packages, want at least 19", n)
	}
}

func TestReadmeArchitectureHelpers(t *testing.T) {
	doc := "# x\n## Architecture\n```mermaid\nflowchart LR\n  DR[drift<br/>apidiff]\n  X[cmd/a<br/>b]\n```\n| `internal/drift` | diff |\n## Results\n| `internal/late` | not here |\n"
	diagram, table := readmeArchitecture(t, doc)
	got := mermaidNames(diagram)
	if !got["drift"] || len(got) != 1 { // cmd/a is not a package node
		t.Errorf("mermaidNames = %v, want only drift", got)
	}
	if table != "| `internal/drift` | diff |" { // the row after ## Results is cut off
		t.Errorf("table = %q", table)
	}
}
