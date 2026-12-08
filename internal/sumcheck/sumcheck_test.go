package sumcheck

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"golang.org/x/mod/sumdb"
	"golang.org/x/mod/sumdb/note"
)

// Two go.sum records served by the fake database. The hashes are arbitrary
// but well-formed; only their equality with the downloaded hash matters.
const (
	hashA     = "h1:Fx8MLYFvyGtn7ZjmvSuDqVoTPTRhWPPu5uVFgjtNpS4="
	hashOther = "h1:dDdS1VDUWaVm9EXvMoLbYAPYUPoUEaMzQfP8w3CBTB0="
)

var records = map[string]string{
	"example.com/a@v1.0.0": "example.com/a v1.0.0 " + hashA + "\nexample.com/a v1.0.0/go.mod h1:xpYJhh3ToJfH6h2gCzSdFx2bmCfiT1FV1CtV7VkfBEc=\n",
	"example.com/b@v1.2.0": "example.com/b v1.2.0 " + hashOther + "\n",
}

// fakeDB is a checksum database served by httptest: x/mod's TestServer
// builds a real Merkle tree and signs its head with a fresh key, and
// sumdb.NewServer serves it with the same URL layout as sum.golang.org.
type fakeDB struct {
	*httptest.Server
	vkey string

	mu   sync.Mutex
	hits []string
	down bool // answer every request with 503
}

func newFakeDB(t *testing.T, name string) *fakeDB {
	t.Helper()
	skey, vkey, err := note.GenerateKey(rand.Reader, name)
	if err != nil {
		t.Fatal(err)
	}
	ts := sumdb.NewTestServer(skey, func(path, vers string) ([]byte, error) {
		if r, ok := records[path+"@"+vers]; ok {
			return []byte(r), nil
		}
		return nil, os.ErrNotExist // served as 404, like an unknown module
	})
	db := &fakeDB{vkey: vkey}
	h := sumdb.NewServer(ts)
	db.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		db.mu.Lock()
		db.hits = append(db.hits, r.URL.Path)
		down := db.down
		db.mu.Unlock()
		if down {
			http.Error(w, "service unavailable", http.StatusServiceUnavailable)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(db.Close)
	return db
}

func (db *fakeDB) gosumdb() string { return db.vkey + " " + db.URL }

func (db *fakeDB) requests() []string {
	db.mu.Lock()
	defer db.mu.Unlock()
	return append([]string(nil), db.hits...)
}

func fetcher(slept *[]time.Duration) *proxy.Client {
	c := proxy.New("")
	c.MinGap = 0
	c.Sleep = func(d time.Duration) {
		if slept != nil {
			*slept = append(*slept, d)
		}
	}
	return c
}

func TestVerifyMatchingHash(t *testing.T) {
	db := newFakeDB(t, "sum.test")
	v, err := New(db.gosumdb(), "", fetcher(nil), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if v.Name() != "sum.test" {
		t.Errorf("Name = %q", v.Name())
	}
	if err := v.Verify(context.Background(), "example.com/a", "v1.0.0", hashA); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	// The client asked for the record, then for the tile that proves the
	// record is in the signed tree.
	got := db.requests()
	if len(got) < 2 || got[0] != "/lookup/example.com/a@v1.0.0" || !strings.HasPrefix(got[1], "/tile/") {
		t.Errorf("requests = %v", got)
	}
}

func TestVerifyMismatch(t *testing.T) {
	db := newFakeDB(t, "sum.test")
	v, err := New(db.gosumdb(), "", fetcher(nil), "")
	if err != nil {
		t.Fatal(err)
	}
	err = v.Verify(context.Background(), "example.com/a", "v1.0.0", hashOther)
	var me *MismatchError
	if !errors.As(err, &me) {
		t.Fatalf("err = %v, want *MismatchError", err)
	}
	if me.Got != hashOther || me.Want != hashA || me.DB != "sum.test" {
		t.Errorf("mismatch = %+v", me)
	}
	want := "checksum mismatch for example.com/a@v1.0.0: downloaded zip has " + hashOther + ", sum.test records " + hashA
	if !strings.HasPrefix(err.Error(), want) {
		t.Errorf("message = %q", err)
	}
}

func TestVerifyOutageIsRetriedThenUnavailable(t *testing.T) {
	db := newFakeDB(t, "sum.test")
	db.down = true
	var slept []time.Duration
	v, err := New(db.gosumdb(), "", fetcher(&slept), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = v.Verify(context.Background(), "example.com/a", "v1.0.0", hashA)
	var ue *UnavailableError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %v, want *UnavailableError", err)
	}
	if !strings.Contains(err.Error(), "cannot verify example.com/a@v1.0.0 against checksum database sum.test") ||
		!strings.Contains(err.Error(), "HTTP 503") {
		t.Errorf("message = %q", err)
	}
	// One attempt and four retries with backoff 0.5 s, 1 s, 2 s, 4 s.
	if n := len(db.requests()); n != 5 {
		t.Errorf("%d requests, want 5", n)
	}
	if fmt.Sprint(slept) != "[500ms 1s 2s 4s]" {
		t.Errorf("slept %v", slept)
	}
}

func TestVerifyUnknownModuleIsUnavailable(t *testing.T) {
	db := newFakeDB(t, "sum.test")
	v, _ := New(db.gosumdb(), "", fetcher(nil), "")
	err := v.Verify(context.Background(), "example.com/missing", "v1.0.0", hashA)
	var ue *UnavailableError
	// x/mod's Lookup formats the cause with %v, so only the text survives.
	if !errors.As(err, &ue) || !strings.Contains(err.Error(), "not found (HTTP 404)") {
		t.Fatalf("err = %v, want *UnavailableError for HTTP 404", err)
	}
}

func TestVerifyCachedRecordWorksOffline(t *testing.T) {
	db := newFakeDB(t, "sum.test")
	cache := t.TempDir()
	v, _ := New(db.gosumdb(), "", fetcher(nil), cache)
	if err := v.Verify(context.Background(), "example.com/a", "v1.0.0", hashA); err != nil {
		t.Fatal(err)
	}
	n := len(db.requests())
	db.down = true
	// A new verifier (a new process) with the same cache reads the record,
	// the tile and the latest tree head from disk.
	v2, _ := New(db.gosumdb(), "", fetcher(nil), cache)
	if err := v2.Verify(context.Background(), "example.com/a", "v1.0.0", hashA); err != nil {
		t.Fatalf("offline Verify: %v", err)
	}
	if got := len(db.requests()); got != n {
		t.Errorf("%d new requests, want 0", got-n)
	}
}

func TestVerifyRejectsWrongKey(t *testing.T) {
	db := newFakeDB(t, "sum.test")
	_, otherKey, err := note.GenerateKey(rand.Reader, "sum.test")
	if err != nil {
		t.Fatal(err)
	}
	v, _ := New(otherKey+" "+db.URL, "", fetcher(nil), "")
	err = v.Verify(context.Background(), "example.com/a", "v1.0.0", hashA)
	var ue *UnavailableError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %v, want *UnavailableError", err)
	}
}

func TestGONOSUMDBSkipsLookup(t *testing.T) {
	db := newFakeDB(t, "sum.test")
	v, _ := New(db.gosumdb(), "corp.example.com,example.com/a", fetcher(nil), "")
	if err := v.Verify(context.Background(), "example.com/a", "v1.0.0", "h1:anything"); !errors.Is(err, ErrSkipped) {
		t.Fatalf("err = %v, want ErrSkipped", err)
	}
	if n := len(db.requests()); n != 0 {
		t.Errorf("%d requests, want 0", n)
	}
}

func TestCancelledContext(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	t.Cleanup(func() { close(block); srv.Close() })
	_, vkey, _ := note.GenerateKey(rand.Reader, "sum.test")
	v, _ := New(vkey+" "+srv.URL, "", fetcher(nil), "")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := v.Verify(ctx, "example.com/a", "v1.0.0", hashA)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want DeadlineExceeded", err)
	}
}

func TestNewParsesGOSUMDB(t *testing.T) {
	_, vkey, _ := note.GenerateKey(rand.Reader, "sum.example.org")
	for _, tc := range []struct {
		in, name, base, err string
	}{
		{in: "", name: "sum.golang.org", base: "https://sum.golang.org"},
		{in: "sum.golang.org", name: "sum.golang.org", base: "https://sum.golang.org"},
		{in: "sum.golang.org https://mirror.example/sumdb/sum.golang.org/", name: "sum.golang.org", base: "https://mirror.example/sumdb/sum.golang.org"},
		{in: "sum.golang.google.cn", name: "sum.golang.org", base: "https://sum.golang.google.cn"},
		{in: vkey, name: "sum.example.org", base: "https://sum.example.org"},
		{in: "sum.example.org", err: "needs its full verifier key"},
		{in: "sum.golang.org ftp://x", err: "invalid URL"},
		{in: "a b c", err: "want"},
	} {
		v, err := New(tc.in, "", fetcher(nil), "")
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("New(%q) err = %v, want %q", tc.in, err, tc.err)
			}
			continue
		}
		if err != nil {
			t.Errorf("New(%q): %v", tc.in, err)
			continue
		}
		if v.Name() != tc.name || v.ops.base != tc.base {
			t.Errorf("New(%q) = %s at %s, want %s at %s", tc.in, v.Name(), v.ops.base, tc.name, tc.base)
		}
	}
	if v, err := New("off", "", fetcher(nil), ""); v != nil || err != nil {
		t.Errorf("off: %v, %v", v, err)
	}
}

func TestFromEnvFallsBackToGOPRIVATE(t *testing.T) {
	env := map[string]string{"GOPRIVATE": "example.com/a"}
	v, err := FromEnv(func(k string) string { return env[k] }, fetcher(nil), "")
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Verify(context.Background(), "example.com/a", "v1.0.0", hashA); !errors.Is(err, ErrSkipped) {
		t.Errorf("GOPRIVATE module: err = %v, want ErrSkipped", err)
	}
	env["GOSUMDB"] = "off"
	if v, err := FromEnv(func(k string) string { return env[k] }, fetcher(nil), ""); v != nil || err != nil {
		t.Errorf("GOSUMDB=off: %v, %v", v, err)
	}
}

// TestRealCobra checks against the real sum.golang.org. It needs the network
// and runs only with SEMVER_DRIFT_NET=1. The expected hash was checked by
// hand twice: it is sum.golang.org's record for cobra v1.8.0, and fetch.Hash
// of the v1.8.0 zip downloaded from proxy.golang.org gives the same value.
func TestRealCobra(t *testing.T) {
	if os.Getenv("SEMVER_DRIFT_NET") != "1" {
		t.Skip("set SEMVER_DRIFT_NET=1 to query sum.golang.org")
	}
	v, err := New("", "", fetcher(nil), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	const cobra180 = "h1:7aJaZx1B85qltLMc546zn58BxxfZdR/W22ej9CFoEf0="
	if err := v.Verify(context.Background(), "github.com/spf13/cobra", "v1.8.0", cobra180); err != nil {
		t.Fatalf("Verify: %v", err)
	}
	err = v.Verify(context.Background(), "github.com/spf13/cobra", "v1.8.0", hashA)
	var me *MismatchError
	if !errors.As(err, &me) || me.Want != cobra180 {
		t.Fatalf("err = %v, want mismatch against %s", err, cobra180)
	}
}
