package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/store"
	"github.com/SameerIndrayan/semver-drift/internal/usage"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
	"gopkg.in/yaml.v3"
)

// spec is openapi.yaml as plain maps, the same bytes the server embeds and serves
type spec struct{ doc map[string]any }

func loadSpec(t *testing.T) *spec {
	t.Helper()
	var doc map[string]any
	if err := yaml.Unmarshal(openAPI, &doc); err != nil {
		t.Fatalf("openapi.yaml: %v", err)
	}
	return &spec{doc: doc}
}

// resolve follows a local $ref like #/components/schemas/Report, more than once if it has to
func (s *spec) resolve(node map[string]any) map[string]any {
	for {
		ref, ok := node["$ref"].(string)
		if !ok {
			return node
		}
		var cur any = s.doc
		for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
			cur = cur.(map[string]any)[part]
		}
		node = cur.(map[string]any)
	}
}

// response finds the schema documented for a path, status and media type, or says why there is none
func (s *spec) response(path string, status int, mediaType string) (map[string]any, error) {
	op, _ := s.doc["paths"].(map[string]any)[path].(map[string]any)["get"].(map[string]any)
	if op == nil {
		return nil, fmt.Errorf("GET %s is not in openapi.yaml", path)
	}
	resp, ok := op["responses"].(map[string]any)[strconv.Itoa(status)].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("GET %s: status %d is not documented", path, status)
	}
	content, _ := s.resolve(resp)["content"].(map[string]any)
	media, ok := content[mediaType].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("GET %s %d: content type %q is not documented", path, status, mediaType)
	}
	return s.resolve(media["schema"].(map[string]any)), nil
}

// validate checks v against the openapi 3.0 schema subset the file uses:
// type, required, properties, additionalProperties, items, enum, nullable, format date-time
func (s *spec) validate(schema map[string]any, v any, at string) []string {
	schema = s.resolve(schema)
	if v == nil {
		if schema["nullable"] == true {
			return nil
		}
		return []string{at + ": null is not allowed"}
	}
	var errs []string
	if enum, ok := schema["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if fmt.Sprint(e) == fmt.Sprint(v) {
				found = true
			}
		}
		if !found {
			errs = append(errs, fmt.Sprintf("%s: %v is not one of %v", at, v, enum))
		}
	}
	switch schema["type"] {
	case "object":
		obj, ok := v.(map[string]any)
		if !ok {
			return append(errs, fmt.Sprintf("%s: want an object, got %T", at, v))
		}
		props, _ := schema["properties"].(map[string]any)
		req, _ := schema["required"].([]any)
		for _, r := range req {
			if _, ok := obj[r.(string)]; !ok {
				errs = append(errs, fmt.Sprintf("%s: required field %q is missing", at, r))
			}
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys) // stable error order
		for _, k := range keys {
			if p, ok := props[k].(map[string]any); ok {
				errs = append(errs, s.validate(p, obj[k], at+"."+k)...)
				continue
			}
			switch ap := schema["additionalProperties"].(type) {
			case bool:
				if !ap {
					errs = append(errs, fmt.Sprintf("%s: field %q is not in the schema", at, k))
				}
			case map[string]any:
				errs = append(errs, s.validate(ap, obj[k], at+"."+k)...)
			}
		}
	case "array":
		arr, ok := v.([]any)
		if !ok {
			return append(errs, fmt.Sprintf("%s: want an array, got %T", at, v))
		}
		items, _ := schema["items"].(map[string]any)
		for i, x := range arr {
			if items != nil {
				errs = append(errs, s.validate(items, x, fmt.Sprintf("%s[%d]", at, i))...)
			}
		}
	case "string":
		str, ok := v.(string)
		if !ok {
			return append(errs, fmt.Sprintf("%s: want a string, got %T", at, v))
		}
		if schema["format"] == "date-time" {
			if _, err := time.Parse(time.RFC3339, str); err != nil {
				errs = append(errs, fmt.Sprintf("%s: %q is not a date-time", at, str))
			}
		}
	case "integer":
		n, ok := v.(json.Number)
		if _, err := n.Int64(); !ok || err != nil {
			errs = append(errs, fmt.Sprintf("%s: want an integer, got %v", at, v))
		}
	case "number":
		if _, ok := v.(json.Number); !ok {
			errs = append(errs, fmt.Sprintf("%s: want a number, got %T", at, v))
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			errs = append(errs, fmt.Sprintf("%s: want a boolean, got %T", at, v))
		}
	default:
		errs = append(errs, fmt.Sprintf("%s: schema has no type the test knows: %v", at, schema["type"]))
	}
	return errs
}

// decode keeps numbers as json.Number so 1.5 cannot pass as an integer
func decode(b []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	return v, nil
}

// contractDiffer answers like the analyzer would: meter from the impact
// fixture on disk, v1.1.0..v1.1.1 of example.com/m unknown with an error, other pairs breaking
type contractDiffer struct{ fx fixtureDiffer }

func (d *contractDiffer) Diff(ctx context.Context, m, a, b string) (*drift.Report, analyze.Timing, error) {
	switch {
	case m == "example.com/meter":
		return d.fx.Diff(ctx, m, a, b)
	case a == "v1.1.0" && b == "v1.1.1":
		return &drift.Report{Module: m, Old: a, New: b, Step: versions.Classify(a, b), Status: drift.StatusUnknown,
			Errors: []string{"v1.1.1: could not import example.com/dep (no required module provides package)"}}, analyze.Timing{}, nil
	}
	return &drift.Report{Module: m, Old: a, New: b, Step: versions.Classify(a, b), Status: drift.StatusBreaking,
		Changes: []drift.Change{
			{Package: m, Symbol: "F", Kind: drift.KindRemoved, Breaking: true, Message: "removed"},
			{Package: m, Symbol: "G", Kind: drift.KindAdded, Message: "added"},
		},
		Counts: map[string]int{"removed": 1, "added": 1}}, analyze.Timing{}, nil
}

type contractCase struct {
	name  string
	h     http.Handler
	route string // the path in openapi.yaml
	query string
	hdr   map[string]string
	want  int
}

// contractCases builds servers in the states each documented response needs
func contractCases(t *testing.T) []contractCase {
	t.Helper()
	root, err := filepath.Abs(impactFx)
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(root, "app")
	mods := []sample.Module{{
		Module: "example.com/m", License: "MIT",
		Releases: []sample.Release{{Version: "v1.0.0", Published: "2024-03-01T10:00:00Z"}, {Version: "v1.1.0"}, {Version: "v1.1.1"}},
		Pairs: []versions.Pair{
			{Old: "v1.0.0", New: "v1.1.0", Step: versions.StepMinor},
			{Old: "v1.1.0", New: "v1.1.1", Step: versions.StepPatch},
		},
	}}
	d := &contractDiffer{fx: fixtureDiffer{t: t}}
	st, _ := store.Open(t.TempDir())
	rep, _, _ := d.Diff(context.Background(), "example.com/m", "v1.0.0", "v1.1.0")
	if _, err := st.Put(rep); err != nil {
		t.Fatal(err)
	}
	full := New(d, mods, []string{"https://pkg.go.dev"})
	full.Store = st
	full.Projects = []string{root}
	do(t, full.Handler(), "/api/v1/diff?module=example.com/m&from=v1.1.0&to=v1.1.1", nil) // history then shows all three statuses

	noStore := New(d, mods, nil)
	badLoad := New(d, mods, nil)
	badLoad.Projects = []string{root}
	badLoad.Usage = func(string, usage.Options) (*usage.Result, error) { return nil, fmt.Errorf("go list: exit status 1") }

	h := full.Handler()
	impactQ := func(dir, mod, to string) string { return strings.TrimPrefix(impactURL(dir, mod, to), "/api/v1/impact") }
	cases := []contractCase{
		{"health", h, "/api/v1/health", "", nil, 200},
		{"history", h, "/api/v1/history", "?module=example.com/m", nil, 200},
		{"history no module", h, "/api/v1/history", "", nil, 400},
		{"history not in sample", h, "/api/v1/history", "?module=example.com/other", nil, 404},
		{"stored history", h, "/api/v1/history/stored", "?module=example.com/m", nil, 200},
		{"stored history empty", h, "/api/v1/history/stored", "?module=example.com/other", nil, 200},
		{"stored history no module", h, "/api/v1/history/stored", "", nil, 400},
		{"stored history store off", noStore.Handler(), "/api/v1/history/stored", "?module=example.com/m", nil, 503},
		{"diff breaking", h, "/api/v1/diff", "?module=example.com/m&from=v1.0.0&to=v1.1.0", nil, 200},
		{"diff unknown", h, "/api/v1/diff", "?module=example.com/m&from=v1.1.0&to=v1.1.1", nil, 200},
		{"diff bad version", h, "/api/v1/diff", "?module=example.com/m&from=1.0&to=v1.1.0", nil, 400},
		{"diff not in sample", h, "/api/v1/diff", "?module=example.com/other&from=v1.0.0&to=v1.1.0", nil, 404},
		{"impact", h, "/api/v1/impact", impactQ(app, "example.com/meter", "v1.1.0"), nil, 200},
		{"impact with tests", h, "/api/v1/impact", impactQ(app, "example.com/meter", "v1.1.0") + "&tests=true", nil, 200},
		{"impact downgrade", h, "/api/v1/impact", impactQ(app, "example.com/meter", "v0.9.0"), nil, 400},
		{"impact outside projects", h, "/api/v1/impact", impactQ(t.TempDir(), "example.com/meter", "v1.1.0"), nil, 403},
		{"impact load fails", badLoad.Handler(), "/api/v1/impact", impactQ(app, "example.com/meter", "v1.1.0"), nil, 422},
		{"openapi", h, "/api/v1/openapi.yaml", "", nil, 200},
	}
	// the guard answers 403 on every path for a foreign host or origin
	for _, path := range []string{"/api/v1/health", "/api/v1/history", "/api/v1/history/stored", "/api/v1/diff", "/api/v1/impact", "/api/v1/openapi.yaml"} {
		cases = append(cases,
			contractCase{"bad host " + path, h, path, "", map[string]string{"Host": "attacker.example:7070"}, 403},
			contractCase{"bad origin " + path, h, path, "", map[string]string{"Origin": "https://evil.example"}, 403})
	}
	return cases
}

// TestContract sends every case to the handler and checks status, content
// type and body against openapi.yaml, then checks every documented
// response was sent by some case. a handler that adds, drops or renames a
// field, sends null for an array or an undocumented status fails here
func TestContract(t *testing.T) {
	sp := loadSpec(t)
	covered := map[string]bool{}
	for _, c := range contractCases(t) {
		rec, _ := do(t, c.h, c.route+c.query, c.hdr)
		if rec.Code != c.want {
			t.Errorf("%s: status %d, the case expects %d: %s", c.name, rec.Code, c.want, rec.Body.String())
			continue
		}
		mt, _, err := mime.ParseMediaType(rec.Header().Get("Content-Type"))
		if err != nil {
			t.Errorf("%s: content type %q: %v", c.name, rec.Header().Get("Content-Type"), err)
			continue
		}
		schema, err := sp.response(c.route, rec.Code, mt)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		covered[fmt.Sprintf("%s %d", c.route, rec.Code)] = true
		var body any = rec.Body.String()
		if mt == "application/json" {
			if body, err = decode(rec.Body.Bytes()); err != nil {
				t.Errorf("%s: %v", c.name, err)
				continue
			}
		}
		for _, e := range sp.validate(schema, body, "body") {
			t.Errorf("%s: %s", c.name, e)
		}
	}
	for path, item := range sp.doc["paths"].(map[string]any) {
		for status := range item.(map[string]any)["get"].(map[string]any)["responses"].(map[string]any) {
			if k := path + " " + status; !covered[k] {
				t.Errorf("documented response %s is never checked by a case", k)
			}
		}
	}
}

// the routes the server registers and the paths in openapi.yaml are the same set
func TestContractRoutes(t *testing.T) {
	sp := loadSpec(t)
	s, _ := newServer()
	var got, want []string
	for p := range s.routes() {
		got = append(got, p)
	}
	for p := range sp.doc["paths"].(map[string]any) {
		want = append(want, p)
	}
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("server routes %v\nopenapi paths %v", got, want)
	}
}

// every object in the spec is closed, else an extra field in a response would pass unnoticed
func TestContractObjectsAreClosed(t *testing.T) {
	sp := loadSpec(t)
	var walk func(node any, at string)
	walk = func(node any, at string) {
		switch n := node.(type) {
		case map[string]any:
			if n["type"] == "object" {
				if _, ok := n["additionalProperties"]; !ok {
					t.Errorf("%s: object schema without additionalProperties", at)
				}
			}
			for k, v := range n {
				walk(v, at+"/"+k)
			}
		case []any:
			for i, v := range n {
				walk(v, fmt.Sprintf("%s/%d", at, i))
			}
		}
	}
	walk(sp.doc, "#")
}

// the validator itself catches each kind of drift, worked by hand on a health body
func TestContractValidatorCatchesDrift(t *testing.T) {
	sp := loadSpec(t)
	schema, err := sp.response("/api/v1/health", 200, "application/json")
	if err != nil {
		t.Fatal(err)
	}
	report := sp.resolve(map[string]any{"$ref": "#/components/schemas/Report"})
	for _, c := range []struct {
		schema map[string]any
		body   string
		want   string // substring of the one error expected, "" for none
	}{
		{schema, `{"status":"ok","modules":3}`, ""},
		{schema, `{"status":"ok","modules":3,"uptime":5}`, `field "uptime" is not in the schema`},
		{schema, `{"status":"ok"}`, `required field "modules" is missing`},
		{schema, `{"status":"ok","modules":"3"}`, "want an integer"},
		{schema, `{"status":"ok","modules":2.5}`, "want an integer"},
		{schema, `{"status":"up","modules":3}`, "is not one of"},
		{report, `{"module":"m","old":"v1.0.0","new":"v1.1.0","step":"minor","status":"compatible","changes":null,"counts":{}}`, "body.changes: null is not allowed"},
		{report, `{"module":"m","old":"v1.0.0","new":"v1.1.0","step":"minor","status":"compatible","changes":[],"counts":{"removed":"1"}}`, "body.counts.removed: want an integer"},
		{report, `{"module":"m","old":"v1.0.0","new":"v1.1.0","step":"minor","status":"compatible","changes":[{"package":"m","symbol":"F","kind":"gone","breaking":true,"message":""}],"counts":{}}`, "body.changes[0].kind"},
	} {
		v, err := decode([]byte(c.body))
		if err != nil {
			t.Fatal(err)
		}
		errs := sp.validate(c.schema, v, "body")
		switch {
		case c.want == "" && len(errs) > 0:
			t.Errorf("%s: unexpected %v", c.body, errs)
		case c.want != "" && (len(errs) != 1 || !strings.Contains(errs[0], c.want)):
			t.Errorf("%s: got %v, want one error with %q", c.body, errs, c.want)
		}
	}
}

// the saved responses the extension's node tests run on must still match the contract
func TestContractExtensionFixtures(t *testing.T) {
	sp := loadSpec(t)
	dir := filepath.Join("..", "..", "extension", "test", "fixtures")
	for file, schema := range map[string]string{
		"history-testify.json":             "History",
		"diff-testify-v1.9.0-v1.10.0.json": "Report",
		"error-not-in-sample.json":         "Error",
		"history-zap.json":                 "History",
		"history-runc.json":                "History",
		"diff-zap-v1.14.1-v1.15.0.json":    "Report",
	} {
		b, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		v, err := decode(b)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		for _, e := range sp.validate(map[string]any{"$ref": "#/components/schemas/" + schema}, v, file) {
			t.Error(e)
		}
	}
}
