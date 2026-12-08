package proxy

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newTestClient(t *testing.T, h http.Handler) (*Client, *[]time.Duration) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New(t.TempDir())
	c.BaseURL = srv.URL
	c.DepsDevURL = srv.URL
	c.MinGap = 0
	var slept []time.Duration
	c.Sleep = func(d time.Duration) { slept = append(slept, d) }
	return c, &slept
}

func TestListEscapesUppercasePath(t *testing.T) {
	var gotPath string
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Write([]byte("v1.0.0\nv1.1.0\n\n"))
	}))
	got, err := c.List(context.Background(), "github.com/BurntSushi/toml")
	if err != nil {
		t.Fatal(err)
	}
	// Upper-case letters become "!" + lower case in proxy URLs.
	if gotPath != "/github.com/!burnt!sushi/toml/@v/list" {
		t.Errorf("requested %q", gotPath)
	}
	if strings.Join(got, ",") != "v1.0.0,v1.1.0" {
		t.Errorf("List = %v", got)
	}
}

func TestNotFoundAndGone(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusGone} {
		c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "not found: unknown revision", status)
		}))
		_, err := c.Info(context.Background(), "example.com/m", "v1.0.0")
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("status %d: err = %v, want ErrNotFound", status, err)
		}
	}
}

func TestRetryOn429WithBackoff(t *testing.T) {
	var calls atomic.Int32
	c, slept := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusTooManyRequests)
		case 2:
			w.Header().Set("Retry-After", "3")
			w.WriteHeader(http.StatusTooManyRequests)
		case 3:
			w.WriteHeader(http.StatusBadGateway)
		default:
			w.Write([]byte(`{"Version":"v1.2.3","Time":"2024-05-06T07:08:09Z"}`))
		}
	}))
	info, err := c.Info(context.Background(), "example.com/m", "v1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if info.Version != "v1.2.3" || info.Time.Year() != 2024 {
		t.Errorf("info = %+v", info)
	}
	// 500 ms, then Retry-After 3 s beats the 1 s backoff, then 2 s.
	want := []time.Duration{500 * time.Millisecond, 3 * time.Second, 2 * time.Second}
	if len(*slept) != len(want) {
		t.Fatalf("slept %v, want %v", *slept, want)
	}
	for i := range want {
		if (*slept)[i] != want[i] {
			t.Errorf("sleep %d = %v, want %v", i, (*slept)[i], want[i])
		}
	}
}

func TestRetryGivesUp(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	c.MaxRetries = 2
	_, err := c.GoMod(context.Background(), "example.com/m", "v1.0.0")
	var he *HTTPError
	if !errors.As(err, &he) || he.Status != 503 {
		t.Fatalf("err = %v", err)
	}
	if calls.Load() != 3 {
		t.Errorf("calls = %d, want 3 (1 + 2 retries)", calls.Load())
	}
}

func TestNoRetryOnBadRequest(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	if _, err := c.GoMod(context.Background(), "example.com/m", "v1.0.0"); err == nil {
		t.Fatal("want error")
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}

func TestCacheHitSkipsNetwork(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte("module example.com/m\n"))
	}))
	for i := 0; i < 3; i++ {
		b, err := c.GoMod(context.Background(), "example.com/m", "v1.0.0")
		if err != nil || string(b) != "module example.com/m\n" {
			t.Fatalf("GoMod = %q, %v", b, err)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}

func TestListExpires(t *testing.T) {
	var calls atomic.Int32
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte("v1.0.0\n"))
	}))
	ctx := context.Background()
	c.List(ctx, "example.com/m")
	c.List(ctx, "example.com/m")
	if calls.Load() != 1 {
		t.Fatalf("fresh list refetched: calls = %d", calls.Load())
	}
	c.ListMaxAge = time.Nanosecond
	time.Sleep(time.Millisecond)
	c.List(ctx, "example.com/m")
	if calls.Load() != 2 {
		t.Errorf("stale list not refetched: calls = %d", calls.Load())
	}
}

func TestZipPathAndSizeLimit(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/@v/v1.0.0.zip") {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(strings.Repeat("x", 100)))
	}))
	p, err := c.ZipPath(context.Background(), "example.com/m", "v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); len(b) != 100 {
		t.Errorf("cached zip has %d bytes", len(b))
	}
	c.MaxBytes = 99
	c.CacheDir = t.TempDir()
	if _, err := c.ZipPath(context.Background(), "example.com/m", "v1.0.0"); err == nil {
		t.Error("oversized body accepted")
	}
}

func TestDepsDevVersion(t *testing.T) {
	var gotURI string
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotURI = r.RequestURI
		w.Write([]byte(`{"publishedAt":"2023-11-01T12:00:00Z","licenses":["Apache-2.0"],"isDefault":true}`))
	}))
	m, err := c.DepsDevVersion(context.Background(), "github.com/spf13/cobra", "v1.8.0")
	if err != nil {
		t.Fatal(err)
	}
	if gotURI != "/v3/systems/go/packages/github.com%2Fspf13%2Fcobra/versions/v1.8.0" {
		t.Errorf("requested %q", gotURI)
	}
	if len(m.Licenses) != 1 || m.Licenses[0] != "Apache-2.0" || m.PublishedAt.Month() != 11 {
		t.Errorf("meta = %+v", m)
	}
}

func TestMinGapSleeps(t *testing.T) {
	c, slept := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("v1.0.0\n"))
	}))
	c.CacheDir = ""
	c.MinGap = time.Hour
	c.List(context.Background(), "example.com/a")
	c.List(context.Background(), "example.com/b")
	if len(*slept) != 1 || (*slept)[0] <= 59*time.Minute {
		t.Errorf("slept %v, want one wait close to 1h", *slept)
	}
}

func TestDepsDevPackage(t *testing.T) {
	c, _ := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI != "/v3/systems/go/packages/github.com%2FBurntSushi%2Ftoml" {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(`{"packageKey":{"system":"GO","name":"github.com/BurntSushi/toml"},"versions":[
{"versionKey":{"system":"GO","name":"github.com/BurntSushi/toml","version":"v1.3.2"},"publishedAt":"2023-06-08T06:35:46Z","isDefault":false},
{"versionKey":{"system":"GO","name":"github.com/BurntSushi/toml","version":"v1.4.0"},"publishedAt":"2024-05-24T13:19:42Z","isDefault":true}]}`))
	}))
	vs, err := c.DepsDevPackage(context.Background(), "github.com/BurntSushi/toml")
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 2 || vs[1].Version != "v1.4.0" || !vs[1].IsDefault || vs[0].PublishedAt.Year() != 2023 {
		t.Errorf("versions = %+v", vs)
	}
}

func TestDepsDevOff(t *testing.T) {
	c := New(t.TempDir())
	c.DepsDevURL = ""
	if _, err := c.DepsDevVersion(context.Background(), "example.com/m", "v1.0.0"); !errors.Is(err, ErrDepsDevOff) {
		t.Errorf("DepsDevVersion: %v", err)
	}
	if _, err := c.DepsDevPackage(context.Background(), "example.com/m"); !errors.Is(err, ErrDepsDevOff) {
		t.Errorf("DepsDevPackage: %v", err)
	}
}
