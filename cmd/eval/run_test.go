package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/eval"
)

// kept results are read back without any network or go command, so measureAll can run on them here
func TestMeasureAllKeepsOrder(t *testing.T) {
	kept := t.TempDir()
	m := &measurer{kept: kept, bases: map[string]*base{}}
	var ups []eval.Upgrade
	for i, mod := range []string{"ex.com/a", "ex.com/b", "ex.com/c", "ex.com/d", "ex.com/e"} {
		u := eval.Upgrade{Consumer: "ex.com/app", Version: "v1.0.0", Module: mod, From: "v1.0.0", Candidates: []string{"v1.1.0"}}
		r := eval.Result{Upgrade: u, Status: eval.StatusMeasured, To: "v1.1.0", ErrLines: i} // errlines tags which file it came from
		b, _ := json.Marshal(r)
		if err := os.WriteFile(filepath.Join(kept, keyName(u)+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
		ups = append(ups, u)
	}
	var progress bytes.Buffer
	got := measureAll(context.Background(), m, ups, 3, &progress)
	for i, r := range got {
		if r.Module != ups[i].Module || r.ErrLines != i {
			t.Errorf("result %d is %s errlines %d, want %s errlines %d", i, r.Module, r.ErrLines, ups[i].Module, i)
		}
	}
	if n := strings.Count(progress.String(), "\n"); n != 5 {
		t.Errorf("%d progress lines, want 5:\n%s", n, progress.String())
	}
	if !strings.Contains(progress.String(), "[5/5]") {
		t.Errorf("no [5/5] line:\n%s", progress.String())
	}
	if got := measureAll(context.Background(), m, ups[:1], 1, nil); got[0].Module != "ex.com/a" {
		t.Errorf("quiet run got %+v", got[0]) // nil progress prints nothing and must not panic
	}
}

func TestReadInputs(t *testing.T) {
	dir := t.TempDir()
	cons := filepath.Join(dir, "consumers.json")
	samp := filepath.Join(dir, "releases.json")
	os.WriteFile(cons, []byte(`[{"module": "ex.com/app", "version": "v1.0.0"}]`), 0o644)
	os.WriteFile(samp, []byte(`[{"module": "ex.com/a"}]`), 0o644)
	cs, mods, err := readInputs(cons, samp)
	if err != nil {
		t.Fatal(err)
	}
	if len(cs) != 1 || cs[0].Module != "ex.com/app" || len(mods) != 1 || mods[0].Module != "ex.com/a" {
		t.Errorf("got %+v %+v", cs, mods)
	}
	os.WriteFile(samp, []byte(`{not json`), 0o644)
	if _, _, err := readInputs(cons, samp); err == nil || !strings.Contains(err.Error(), samp) {
		t.Errorf("broken sample: got %v, want an error naming the file", err)
	}
}
