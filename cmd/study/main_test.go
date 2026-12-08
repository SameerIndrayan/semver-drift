package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/study"
	"github.com/SameerIndrayan/semver-drift/internal/testproxy"
)

// The sample lists the three hand-written tally releases (see
// testdata/fixtures/tally/README.md) and a v1.1.1 the proxy does not
// serve, a module whose release list failed and one with no release.
const tallySample = `[
 {"module": "example.com/empty", "releases": [], "pairs": []},
 {"module": "example.com/gone", "releases": [], "pairs": [], "error": "list example.com/gone: not found"},
 {"module": "example.com/tally", "releases": [
   {"version": "v1.0.0"}, {"version": "v1.0.1"}, {"version": "v1.1.0"}, {"version": "v1.1.1"}],
  "pairs": [
   {"old": "v1.0.0", "new": "v1.0.1", "step": "patch"},
   {"old": "v1.0.1", "new": "v1.1.0", "step": "minor"},
   {"old": "v1.1.0", "new": "v1.1.1", "step": "patch"}]}
]`

// Worked by hand: patch 2 pairs (1 compatible, 1 unknown because v1.1.1
// cannot be downloaded), minor 1 pair (breaking). Wilson intervals:
// 0 of 1 is [0, 79.3%], 1 of 1 is [20.7%, 100%], 1 of 2 is [9.5%, 90.5%].
const tallyTable = `| pairs | modules | pairs analysed | compatible | breaking | unknown | breaking share (95% CI) | if unknowns were compatible / breaking | modules with a breaking pair |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| v1+ patch | 1 | 2 | 1 | 0 | 1 | 0.0% (0.0%-79.3%) | 0.0% / 50.0% | 0 |
| v1+ minor | 1 | 1 | 0 | 1 | 0 | 100.0% (20.7%-100.0%) | 100.0% / 100.0% | 1 |
| v1+ patch and minor | 1 | 3 | 1 | 1 | 1 | 50.0% (9.5%-90.5%) | 33.3% / 66.7% | 1 |
| v0 (no promise) | 0 | 0 | 0 | 0 | 0 | n/a | 0.0% / 0.0% | 0 |

Unknown pairs: 1 (download 1).
Sample: 3 modules; 1 with at least one studied pair; 2 skipped (no tagged release 1, release list error 1); 0 pairs of other steps skipped.

Modules with the most breaking v1+ patch and minor pairs:

| module | patch and minor pairs | breaking | unknown |
|---|---:|---:|---:|
| example.com/tally | 3 | 1 | 1 |
`

func TestStudyOnTallyFixture(t *testing.T) {
	fx := filepath.Join("..", "..", "testdata", "fixtures", "tally")
	srv := testproxy.New(t, "example.com/tally", []testproxy.Release{
		{Version: "v1.0.0", Dir: filepath.Join(fx, "v1.0.0")},
		{Version: "v1.0.1", Dir: filepath.Join(fx, "v1.0.1")},
		{Version: "v1.1.0", Dir: filepath.Join(fx, "v1.1.0")},
	})
	dir := t.TempDir()
	samplePath := filepath.Join(dir, "releases.json")
	if err := os.WriteFile(samplePath, []byte(tallySample), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "results")
	args := []string{"-sample", samplePath, "-out", out, "-cache", filepath.Join(dir, "cache"),
		"-proxy", srv.URL, "-sumdb", "off", "-retries", "0", "-q"}
	var stdout, stderr bytes.Buffer
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if stdout.String() != tallyTable {
		t.Errorf("stdout:\n%s\nwant:\n%s", stdout.String(), tallyTable)
	}
	md, err := os.ReadFile(filepath.Join(out, "study.md"))
	if err != nil || string(md) != tallyTable {
		t.Errorf("study.md differs from stdout (%v)", err)
	}
	b, err := os.ReadFile(filepath.Join(out, "study.json"))
	if err != nil {
		t.Fatal(err)
	}
	var res study.Result
	if err := json.Unmarshal(b, &res); err != nil {
		t.Fatal(err)
	}
	ps := res.Modules[0].Pairs
	if len(ps) != 3 || ps[1].Status != "breaking" || len(ps[1].Changes) != 1 || ps[1].Changes[0].Symbol != "(*Counter).Add" ||
		ps[1].Compatible != 2 || ps[2].Reason != "download" || !strings.Contains(ps[2].Errors[0], "v1.1.1") {
		t.Errorf("pairs = %+v", ps)
	}

	// A second run answers the two finished pairs from the report store:
	// only the unknown pair asks the proxy again.
	before := srv.TotalHits()
	stdout.Reset()
	if code := run(args, &stdout, &stderr); code != 0 || stdout.String() != tallyTable {
		t.Fatalf("second run: exit %d\n%s", code, stdout.String())
	}
	if n := srv.TotalHits() - before; n != 1 {
		t.Errorf("second run made %d proxy requests, want 1 (the missing v1.1.1 zip)", n)
	}
}

func TestStudyRejectsBadSample(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "releases.json")
	os.WriteFile(p, []byte(`[{"module":"example.com/m","releases":[{"version":"v1.0.1"},{"version":"v1.0.0"}],"pairs":[]}]`), 0o644)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-sample", p, "-cache", dir}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "out of order") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestReachable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r) // any answer means the network path works
	}))
	if err := reachable(context.Background(), srv.URL); err != nil {
		t.Errorf("answering server: %v", err)
	}
	srv.Close()
	if err := reachable(context.Background(), srv.URL); err == nil {
		t.Error("closed server reported reachable")
	}
}

func TestProbeURLs(t *testing.T) {
	for _, c := range []struct {
		sumdb string
		want  []string
	}{
		{"", []string{"P", "https://sum.golang.org"}},
		{"off", []string{"P"}},
		{"sum.golang.org", []string{"P", "https://sum.golang.org"}},
		{"sum.example.com+abc123+AQ", []string{"P", "https://sum.example.com"}},
		{"sum.example.com+abc123+AQ https://mirror.example.com/sumdb", []string{"P", "https://mirror.example.com/sumdb"}},
	} {
		if got := probeURLs("P", c.sumdb); strings.Join(got, " ") != strings.Join(c.want, " ") {
			t.Errorf("probeURLs(%q) = %v, want %v", c.sumdb, got, c.want)
		}
	}
}
