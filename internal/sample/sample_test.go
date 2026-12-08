package sample

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

func TestDirectRequires(t *testing.T) {
	gomod := []byte(`module example.com/big

go 1.22

require (
	github.com/b/two v1.2.0
	github.com/a/one v0.3.0
	k8s.io/api v0.31.0
	github.com/c/three v1.0.0 // indirect
)

require gopkg.in/yaml.v3 v3.0.1
`)
	got, err := DirectRequires(gomod, []string{"k8s.io/"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"github.com/a/one", "github.com/b/two", "gopkg.in/yaml.v3"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestHistory(t *testing.T) {
	files := map[string]string{
		"/example.com/m/@v/list": "v1.0.0\nv1.1.0\nv1.1.1\nv1.2.0-rc.1\nv1.2.0\nv0.9.0\n",
		// v1.1.1 is retracted in the latest go.mod.
		"/example.com/m/@v/v1.2.0.mod":                            "module example.com/m\n\nretract v1.1.1\n",
		"/v3/systems/go/packages/example.com%2Fm/versions/v1.2.0": `{"licenses":["MIT"]}`,
		"/v3/systems/go/packages/example.com%2Fm": `{"versions":[
			{"versionKey":{"version":"v1.0.0"},"publishedAt":"2024-01-02T03:04:05Z"},
			{"versionKey":{"version":"v1.2.0"},"publishedAt":"2024-06-01T00:00:00Z"}]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[r.URL.EscapedPath()]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(b))
	}))
	defer srv.Close()
	c := proxy.New(t.TempDir())
	c.BaseURL, c.DepsDevURL, c.MinGap = srv.URL, srv.URL, 0

	m := History(context.Background(), c, "example.com/m")
	if m.Error != "" || m.License != "MIT" || m.Retractions != 1 {
		t.Fatalf("module = %+v", m)
	}
	wantRel := []Release{
		{"v0.9.0", ""},
		{"v1.0.0", "2024-01-02T03:04:05Z"},
		{"v1.1.0", ""},
		{"v1.2.0", "2024-06-01T00:00:00Z"},
	}
	if !reflect.DeepEqual(m.Releases, wantRel) {
		t.Errorf("releases = %+v", m.Releases)
	}
	wantPairs := []versions.Pair{
		{Old: "v0.9.0", New: "v1.0.0", Step: versions.StepV0},
		{Old: "v1.0.0", New: "v1.1.0", Step: versions.StepMinor},
		{Old: "v1.1.0", New: "v1.2.0", Step: versions.StepMinor},
	}
	if !reflect.DeepEqual(m.Pairs, wantPairs) {
		t.Errorf("pairs = %+v", m.Pairs)
	}
	if err := Validate([]Module{m}); err != nil {
		t.Error(err)
	}

	missing := History(context.Background(), c, "example.com/gone")
	if missing.Error == "" || len(missing.Releases) != 0 {
		t.Errorf("missing module = %+v", missing)
	}
}

func TestValidateCatchesBadSample(t *testing.T) {
	bad := []Module{{Module: "m", Releases: []Release{{Version: "v1.0.0"}, {Version: "v1.0.1"}},
		Pairs: []versions.Pair{{Old: "v1.0.0", New: "v1.0.1", Step: versions.StepMinor}}}}
	if Validate(bad) == nil {
		t.Error("wrong step accepted")
	}
	unordered := []Module{{Module: "m", Releases: []Release{{Version: "v1.1.0"}, {Version: "v1.0.0"}}}}
	if Validate(unordered) == nil {
		t.Error("unordered releases accepted")
	}
}

// The committed extract (data/sample) must stay valid and contain facts
// that can be checked by hand against the proxy.
func TestCommittedSample(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "data", "sample", "releases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ms []Module
	if err := json.Unmarshal(b, &ms); err != nil {
		t.Fatal(err)
	}
	if err := Validate(ms); err != nil {
		t.Fatal(err)
	}
	byPath := map[string]Module{}
	for _, m := range ms {
		byPath[m.Module] = m
	}
	cobra, ok := byPath["github.com/spf13/cobra"]
	if !ok || cobra.License != "Apache-2.0" {
		t.Fatalf("cobra missing or wrong licence: %+v", cobra.License)
	}
	found := false
	for _, p := range cobra.Pairs {
		if p.Old == "v1.7.0" && p.New == "v1.8.0" && p.Step == versions.StepMinor {
			found = true
		}
	}
	if !found {
		t.Error("cobra v1.7.0 -> v1.8.0 minor pair missing")
	}
	yaml := byPath["gopkg.in/yaml.v3"]
	if len(yaml.Pairs) != 1 || yaml.Pairs[0] != (versions.Pair{Old: "v3.0.0", New: "v3.0.1", Step: versions.StepPatch}) {
		t.Errorf("yaml.v3 pairs = %+v", yaml.Pairs)
	}
}
