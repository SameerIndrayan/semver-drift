package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// two pairs, both flagged breaking by the tool; the label agrees on one
const miniStudy = `{"modules": [{"module": "example.com/m", "releases": 3, "pairs": [
 {"old": "v1.0.0", "new": "v1.0.1", "step": "patch", "status": "breaking", "incompatible_changes": 1,
  "changes": [{"package": "example.com/m", "symbol": "Version", "kind": "other", "breaking": true, "message": "value changed from \"1.0.0\" to \"1.0.1\""}]},
 {"old": "v1.0.1", "new": "v1.1.0", "step": "minor", "status": "breaking", "incompatible_changes": 1,
  "changes": [{"package": "example.com/m", "symbol": "Foo", "kind": "removed", "breaking": true, "message": "removed"}]}]}]}`

const miniLabels = `module,old,new,step,label,note
example.com/m,v1.0.0,v1.0.1,patch,compatible,only the Version constant changed value
example.com/m,v1.0.1,v1.1.0,minor,breaking,Foo removed
`

func TestAgreeWritesResults(t *testing.T) {
	dir := t.TempDir()
	sp, lp, out := filepath.Join(dir, "study.json"), filepath.Join(dir, "labels.csv"), filepath.Join(dir, "res")
	os.WriteFile(sp, []byte(miniStudy), 0o644)
	os.WriteFile(lp, []byte(miniLabels), 0o644)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-study", sp, "-labels", lp, "-out", out}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	md, err := os.ReadFile(filepath.Join(out, "agreement.md"))
	if err != nil || string(md) != stdout.String() {
		t.Fatalf("agreement.md differs from stdout (%v)", err)
	}
	for _, want := range []string{"| breaking | 1 | 1 | 2 |", "Agreement: 1 of 2, 50.0%",
		"| example.com/m | v1.0.0..v1.0.1 | patch | breaking (1) | compatible | only the Version constant changed value |"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("missing %q in\n%s", want, stdout.String())
		}
	}
	var r struct {
		Compared      int `json:"compared"`
		Disagreements []struct {
			Changes []struct{ Symbol string } `json:"changes"`
		} `json:"disagreements"`
	}
	b, _ := os.ReadFile(filepath.Join(out, "agreement.json"))
	if err := json.Unmarshal(b, &r); err != nil || r.Compared != 2 || len(r.Disagreements) != 1 || r.Disagreements[0].Changes[0].Symbol != "Version" {
		t.Fatalf("agreement.json: %+v %v", r, err)
	}
}

func TestDrawPrintsCSV(t *testing.T) {
	dir := t.TempDir()
	sp := filepath.Join(dir, "study.json")
	os.WriteFile(sp, []byte(miniStudy), 0o644)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-study", sp, "-draw", "-n", "5", "-per-module", "5"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	want := "module,old,new,step,label,note\nexample.com/m,v1.0.0,v1.0.1,patch,,\nexample.com/m,v1.0.1,v1.1.0,minor,,\n"
	if stdout.String() != want {
		t.Errorf("got\n%s", stdout.String())
	}
}

func TestBadLabelsFail(t *testing.T) {
	dir := t.TempDir()
	sp, lp := filepath.Join(dir, "study.json"), filepath.Join(dir, "labels.csv")
	os.WriteFile(sp, []byte(miniStudy), 0o644)
	os.WriteFile(lp, []byte("module,old,new,step,label,note\nexample.com/m,v1.0.0,v1.0.1,patch,yes,x\n"), 0o644)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-study", sp, "-labels", lp, "-out", ""}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "line 2") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

// the committed labels must still match the committed study and results
func TestCommittedLabels(t *testing.T) {
	root := filepath.Join("..", "..")
	var stdout, stderr bytes.Buffer
	args := []string{"-study", filepath.Join(root, "data", "results", "study.json"), "-labels", filepath.Join(root, "data", "labels.csv"), "-out", ""}
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	md, err := os.ReadFile(filepath.Join(root, "data", "results", "agreement.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(md) != stdout.String() {
		t.Errorf("data/results/agreement.md is stale, run go run ./cmd/agree")
	}
}
