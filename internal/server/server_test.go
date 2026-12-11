package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"github.com/SameerIndrayan/semver-drift/internal/surface"
	"github.com/SameerIndrayan/semver-drift/internal/usage"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

type stubDiffer struct{ calls int }

func (d *stubDiffer) Diff(ctx context.Context, m, a, b string) (*drift.Report, analyze.Timing, error) {
	d.calls++
	return &drift.Report{Module: m, Old: a, New: b, Step: versions.Classify(a, b), Status: drift.StatusBreaking,
		Changes: []drift.Change{{Package: m, Symbol: "F", Kind: drift.KindRemoved, Breaking: true, Message: "removed"}}}, analyze.Timing{}, nil
}

func newServer() (*Server, *stubDiffer) {
	d := &stubDiffer{}
	mods := []sample.Module{{
		Module: "example.com/m", License: "MIT",
		Releases: []sample.Release{{Version: "v1.0.0"}, {Version: "v1.1.0"}, {Version: "v1.1.1"}},
		Pairs: []versions.Pair{
			{Old: "v1.0.0", New: "v1.1.0", Step: versions.StepMinor},
			{Old: "v1.1.0", New: "v1.1.1", Step: versions.StepPatch},
		},
	}}
	return New(d, mods, []string{"https://pkg.go.dev", "chrome-extension://*"}), d
}

func do(t *testing.T, h http.Handler, target string, hdr map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Host = "127.0.0.1:7070"
	for k, v := range hdr {
		if k == "Host" {
			req.Host = v
		} else {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var body map[string]any
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("bad JSON %q: %v", rec.Body.String(), err)
		}
	}
	return rec, body
}

func errCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func TestHealth(t *testing.T) {
	s, _ := newServer()
	rec, body := do(t, s.Handler(), "/api/v1/health", nil)
	if rec.Code != 200 || body["status"] != "ok" || body["modules"] != 1.0 {
		t.Errorf("%d %v", rec.Code, body)
	}
}

func TestHistoryBeforeAndAfterDiff(t *testing.T) {
	s, d := newServer()
	h := s.Handler()
	rec, body := do(t, h, "/api/v1/history?module=example.com/m", nil)
	if rec.Code != 200 {
		t.Fatalf("%d %v", rec.Code, body)
	}
	pairs := body["pairs"].([]any)
	if len(pairs) != 2 || pairs[0].(map[string]any)["status"] != "not_analysed" {
		t.Fatalf("pairs = %v", pairs)
	}

	rec, body = do(t, h, "/api/v1/diff?module=example.com/m&from=v1.0.0&to=v1.1.0", nil)
	if rec.Code != 200 || body["status"] != "breaking" || body["step"] != "minor" {
		t.Fatalf("%d %v", rec.Code, body)
	}
	do(t, h, "/api/v1/diff?module=example.com/m&from=v1.0.0&to=v1.1.0", nil)
	if d.calls != 1 {
		t.Errorf("differ called %d times, want 1 (cached)", d.calls)
	}

	_, body = do(t, h, "/api/v1/history?module=example.com/m", nil)
	p0 := body["pairs"].([]any)[0].(map[string]any)
	if p0["status"] != "breaking" || p0["breaking"] != 1.0 || p0["violation"] != true {
		t.Errorf("pair after diff = %v", p0)
	}
}

func TestHistoryAndDiffSurviveRestart(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, d := newServer()
	s.Store = st
	// The stub differ does not write the store; the analyzer does. Here
	// the first run's result is written by hand, as the analyzer would.
	rep, _, _ := d.Diff(context.Background(), "example.com/m", "v1.0.0", "v1.1.0")
	if _, err := st.Put(rep); err != nil {
		t.Fatal(err)
	}
	d.calls = 0

	// A server started later with the same store directory.
	s2, d2 := newServer()
	s2.Store = st
	h := s2.Handler()
	_, body := do(t, h, "/api/v1/history?module=example.com/m", nil)
	pairs := body["pairs"].([]any)
	p0, p1 := pairs[0].(map[string]any), pairs[1].(map[string]any)
	if p0["status"] != "breaking" || p0["breaking"] != 1.0 || p0["violation"] != true {
		t.Errorf("stored pair = %v", p0)
	}
	if p1["status"] != "not_analysed" {
		t.Errorf("pair never analysed = %v", p1)
	}
	rec, body := do(t, h, "/api/v1/diff?module=example.com/m&from=v1.0.0&to=v1.1.0", nil)
	if rec.Code != 200 || body["status"] != "breaking" || d2.calls != 0 {
		t.Errorf("diff after restart: %d %v, differ called %d times", rec.Code, body, d2.calls)
	}
}

func TestCorruptStoredReportGoesToDiffer(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	p, _ := st.Path("example.com/m", "v1.0.0", "v1.1.0")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("{not json"), 0o644)
	s, d := newServer()
	s.Store = st
	h := s.Handler()
	_, body := do(t, h, "/api/v1/history?module=example.com/m", nil)
	if p0 := body["pairs"].([]any)[0].(map[string]any); p0["status"] != "not_analysed" {
		t.Errorf("corrupt file shown as %v", p0)
	}
	rec, body := do(t, h, "/api/v1/diff?module=example.com/m&from=v1.0.0&to=v1.1.0", nil)
	if rec.Code != 200 || body["status"] != "breaking" || d.calls != 1 {
		t.Errorf("%d %v, differ called %d times, want 1", rec.Code, body, d.calls)
	}
}

func TestErrors(t *testing.T) {
	s, d := newServer()
	h := s.Handler()
	cases := []struct {
		target string
		status int
		code   string
	}{
		{"/api/v1/history", 400, "bad_request"},
		{"/api/v1/history?module=example.com/other", 404, "module_not_in_sample"},
		{"/api/v1/diff?module=example.com/m&from=1.0&to=v1.1.0", 400, "bad_request"},
		{"/api/v1/diff?module=example.com/other&from=v1.0.0&to=v1.1.0", 404, "module_not_in_sample"},
		{"/api/v1/diff?module=example.com/m&from=v1.1.0&to=v1.0.0", 400, "bad_request"}, // reversed
		{"/api/v1/diff?module=example.com/m&from=v1.1.0&to=v1.1.0", 400, "bad_request"}, // same version
		{"/api/v1/diff?module=example.com/m&from=v1.0&to=v1.1", 400, "bad_request"},     // short forms
	}
	for _, c := range cases {
		rec, body := do(t, h, c.target, nil)
		if rec.Code != c.status || errCode(body) != c.code {
			t.Errorf("%s: %d %v, want %d %s", c.target, rec.Code, body, c.status, c.code)
		}
	}
	if d.calls != 0 {
		t.Errorf("differ called %d times for bad pairs, want 0", d.calls)
	}
	rec, _ := do(t, h, "/api/v1/nope", nil)
	if rec.Code != 404 {
		t.Errorf("unknown route: %d", rec.Code)
	}
}

func TestOrigins(t *testing.T) {
	s, _ := newServer()
	h := s.Handler()
	for origin, ok := range map[string]bool{
		"https://pkg.go.dev":              true,
		"chrome-extension://abcdefghijkl": true,
		"chrome-extension://":             false,
		"https://evil.example":            false,
		"https://pkg.go.dev.evil.example": false,
	} {
		rec, body := do(t, h, "/api/v1/health", map[string]string{"Origin": origin})
		if ok && (rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != origin) {
			t.Errorf("%s: %d, ACAO %q", origin, rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
		}
		if !ok && (rec.Code != 403 || errCode(body) != "origin_not_allowed") {
			t.Errorf("%s: %d %v, want 403", origin, rec.Code, body)
		}
	}
	// No Origin header (curl, the CLI) is fine and gets no CORS header.
	rec, _ := do(t, h, "/api/v1/health", nil)
	if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Errorf("no origin: %d %q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
}

func TestHostHeaderBlocksRebinding(t *testing.T) {
	s, _ := newServer()
	h := s.Handler()
	for host, ok := range map[string]bool{
		"127.0.0.1:7070": true, "localhost:7070": true, "[::1]:7070": true, "localhost": true,
		"attacker.example:7070": false, "10.0.0.5:7070": false,
	} {
		rec, body := do(t, h, "/api/v1/health", map[string]string{"Host": host})
		if ok != (rec.Code == 200) {
			t.Errorf("host %s: %d %v", host, rec.Code, body)
		}
	}
}

func TestCheckLoopback(t *testing.T) {
	for addr, ok := range map[string]bool{
		"127.0.0.1:7070": true, "localhost:0": true, "[::1]:7070": true,
		"0.0.0.0:7070": false, ":7070": false, "192.168.1.2:7070": false, "nonsense": false,
	} {
		if err := CheckLoopback(addr); (err == nil) != ok {
			t.Errorf("CheckLoopback(%s) = %v", addr, err)
		}
	}
}

func TestOpenAPIServed(t *testing.T) {
	s, _ := newServer()
	rec, _ := do(t, s.Handler(), "/api/v1/openapi.yaml", nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "/api/v1/diff:") {
		t.Errorf("openapi: %d", rec.Code)
	}
}

func TestStoredHistory(t *testing.T) {
	st, _ := store.Open(t.TempDir())
	s, d := newServer()
	s.Store = st
	h := s.Handler()
	// nothing stored yet is an empty timeline, not an error
	rec, body := do(t, h, "/api/v1/history/stored?module=example.com/m", nil)
	if rec.Code != 200 || len(body["pairs"].([]any)) != 0 || body["license"] != "MIT" {
		t.Fatalf("%d %v", rec.Code, body)
	}
	// a pair analysed through diff is written by the analyzer, done here by hand
	rep, _, _ := d.Diff(context.Background(), "example.com/m", "v1.0.0", "v1.1.0")
	st.Put(rep)
	// a module outside the sample, stored by an earlier cli history run
	other, _, _ := d.Diff(context.Background(), "example.com/other", "v2.0.0", "v2.0.1")
	st.Put(other)
	d.calls = 0

	_, body = do(t, h, "/api/v1/history/stored?module=example.com/m", nil)
	pairs := body["pairs"].([]any)
	p0 := pairs[0].(map[string]any)
	if len(pairs) != 1 || p0["status"] != "breaking" || p0["violation"] != true || p0["incompatible_changes"] != 1.0 || p0["from_store"] != true {
		t.Errorf("stored pairs = %v", pairs)
	}
	sum := body["summary"].(map[string]any)
	if sum["releases"] != 2.0 || sum["breaking"] != 1.0 || sum["violations"] != 1.0 {
		t.Errorf("summary = %v", sum)
	}
	rec, body = do(t, h, "/api/v1/history/stored?module=example.com/other", nil)
	if rec.Code != 200 || len(body["pairs"].([]any)) != 1 || body["license"] != nil {
		t.Errorf("module outside the sample: %d %v", rec.Code, body) // no licence known, field left out
	}
	if d.calls != 0 {
		t.Errorf("stored history analysed %d pairs, want 0", d.calls)
	}

	for target, want := range map[string]string{
		"/api/v1/history/stored":                  "bad_request",
		"/api/v1/history/stored?module=../../etc": "bad_request",
	} {
		rec, body := do(t, h, target, nil)
		if rec.Code != 400 || errCode(body) != want {
			t.Errorf("%s: %d %v", target, rec.Code, body)
		}
	}
	s.Store = nil // serve -store off
	rec, body = do(t, h, "/api/v1/history/stored?module=example.com/m", nil)
	if rec.Code != 503 || errCode(body) != "store_off" {
		t.Errorf("no store: %d %v", rec.Code, body)
	}
}

var impactFx = filepath.Join("..", "..", "testdata", "fixtures", "impact")

// fixtureDiffer diffs the two meter releases of the impact fixture from disk, no proxy
type fixtureDiffer struct {
	t     *testing.T
	calls int
}

func (d *fixtureDiffer) Diff(ctx context.Context, m, a, b string) (*drift.Report, analyze.Timing, error) {
	d.calls++
	load := func(v string) *surface.Surface {
		s, err := surface.Load(filepath.Join(impactFx, "meter", v), m, v)
		if err != nil {
			d.t.Fatal(err)
		}
		return s
	}
	return drift.Compare(load(a), load(b)), analyze.Timing{}, nil
}

func impactServer(t *testing.T) (*Server, *fixtureDiffer, string) {
	t.Helper()
	root, err := filepath.Abs(impactFx)
	if err != nil {
		t.Fatal(err)
	}
	d := &fixtureDiffer{t: t}
	s := New(d, nil, nil)
	s.Projects = []string{root}
	return s, d, root
}

func impactURL(dir, mod, to string) string {
	return "/api/v1/impact?" + url.Values{"dir": {dir}, "module": {mod}, "to": {to}}.Encode()
}

// the same four lines as the table in testdata/fixtures/impact/README.md, checked there against go build
func TestImpactFixture(t *testing.T) {
	s, d, root := impactServer(t)
	h := s.Handler()
	app := filepath.Join(root, "app")
	rec, body := do(t, h, impactURL(app, "example.com/meter", "v1.1.0"), nil)
	if rec.Code != 200 {
		t.Fatalf("%d %v", rec.Code, body)
	}
	var got []string
	for _, x := range body["hits"].([]any) {
		hit := x.(map[string]any)
		got = append(got, fmt.Sprintf("%s:%v:%v %s", hit["file"], hit["line"], hit["col"], hit["change"].(map[string]any)["symbol"]))
	}
	want := "main.go:15:18 Parse,main.go:20:14 Reading.Scale,main.go:23:16 Base.Label,main.go:24:16 Source.Close"
	if strings.Join(got, ",") != want {
		t.Errorf("hits %v, want %s", got, want)
	}
	if body["affected"] != true || body["from"] != "v1.0.0" || body["breaking_changes"] != 5.0 || body["refs"] != 12.0 ||
		body["replace"] != "../meter/v1.0.0" || len(body["unused_breaking"].([]any)) != 1 {
		t.Errorf("header %v", body)
	}
	do(t, h, impactURL(app, "example.com/meter", "v1.1.0"), nil)
	if d.calls != 1 {
		t.Errorf("differ called %d times, want 1 (the pair is cached)", d.calls)
	}
}

func TestImpactErrors(t *testing.T) {
	s, _, root := impactServer(t)
	h := s.Handler()
	app := filepath.Join(root, "app")
	outside := t.TempDir()
	allowed := t.TempDir()
	s.Projects = append(s.Projects, allowed)
	link := filepath.Join(allowed, "link") // inside an allowed root but pointing out of it
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(root, "app", "..", "..", "usage") // outside the root once cleaned
	cases := []struct {
		target string
		status int
		code   string
	}{
		{"/api/v1/impact?module=example.com/meter&to=v1.1.0", 400, "bad_request"},
		{impactURL(app, "example.com/meter", "1.1"), 400, "bad_request"},
		{impactURL(app, "example.com/meter", "v1.1.0") + "&tests=maybe", 400, "bad_request"},
		{impactURL("app", "example.com/meter", "v1.1.0"), 403, "project_not_allowed"}, // relative
		{impactURL(outside, "example.com/meter", "v1.1.0"), 403, "project_not_allowed"},
		{impactURL(link, "example.com/meter", "v1.1.0"), 403, "project_not_allowed"},
		{impactURL(sibling, "example.com/meter", "v1.1.0"), 403, "project_not_allowed"},
		{impactURL(app, "example.com/other", "v1.1.0"), 400, "bad_request"},  // go.mod does not require it
		{impactURL(app, "example.com/meter", "v1.0.0"), 400, "bad_request"},  // the required version
		{impactURL(app, "example.com/meter", "v0.9.0"), 400, "bad_request"},  // a downgrade
		{impactURL(root, "example.com/meter", "v1.1.0"), 400, "bad_request"}, // no go.mod at the root
	}
	for _, c := range cases {
		rec, body := do(t, h, c.target, nil)
		if rec.Code != c.status || errCode(body) != c.code {
			t.Errorf("%s: %d %v, want %d %s", c.target, rec.Code, body, c.status, c.code)
		}
	}

	s.Usage = func(string, usage.Options) (*usage.Result, error) { return nil, fmt.Errorf("go list failed") }
	rec, body := do(t, h, impactURL(app, "example.com/meter", "v1.1.0"), nil)
	if rec.Code != 422 || errCode(body) != "project_not_loaded" {
		t.Errorf("load failure: %d %v", rec.Code, body)
	}
	s.Projects = nil // serve without -projects
	rec, body = do(t, h, impactURL(app, "example.com/meter", "v1.1.0"), nil)
	if rec.Code != 403 || errCode(body) != "project_not_allowed" {
		t.Errorf("impact off: %d %v", rec.Code, body)
	}
}

func TestDiffNeverSendsNull(t *testing.T) {
	s, _ := newServer() // the stub report has no counts
	rec, body := do(t, s.Handler(), "/api/v1/diff?module=example.com/m&from=v1.0.0&to=v1.1.0", nil)
	if rec.Code != 200 || body["counts"] == nil || body["changes"] == nil {
		t.Errorf("%d %v", rec.Code, body)
	}
}
