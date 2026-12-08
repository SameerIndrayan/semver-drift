package testproxy

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"

	"golang.org/x/mod/sumdb"
	"golang.org/x/mod/sumdb/dirhash"
	"golang.org/x/mod/sumdb/note"
)

// SumDB is a checksum database served over HTTP for tests. x/mod's
// sumdb.TestServer keeps a real Merkle tree and signs its head with a key
// made for this server, and sumdb.NewServer serves it with the same URL
// layout as sum.golang.org, so a client verifies its answers exactly as it
// would verify the real database's.
type SumDB struct {
	*httptest.Server
	Key string // verifier key, "name+hash+key"

	mu   sync.Mutex
	hits []string
	down bool
}

// NewSumDB serves records, keyed "path@version", each holding the go.sum
// lines for that version. Unknown modules get 404 like on sum.golang.org.
func NewSumDB(t TB, name string, records map[string]string) *SumDB {
	t.Helper()
	skey, vkey, err := note.GenerateKey(rand.Reader, name)
	if err != nil {
		t.Fatal(err)
	}
	ts := sumdb.NewTestServer(skey, func(path, vers string) ([]byte, error) {
		if r, ok := records[path+"@"+vers]; ok {
			return []byte(r), nil
		}
		return nil, os.ErrNotExist
	})
	h := sumdb.NewServer(ts)
	db := &SumDB{Key: vkey}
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

// GOSUMDB is the GOSUMDB value that points a client at this server.
func (db *SumDB) GOSUMDB() string { return db.Key + " " + db.URL }

// SetDown makes every later request fail with 503, as in an outage.
func (db *SumDB) SetDown(down bool) {
	db.mu.Lock()
	defer db.mu.Unlock()
	db.down = down
}

// Requests returns the paths requested so far.
func (db *SumDB) Requests() []string {
	db.mu.Lock()
	defer db.mu.Unlock()
	return append([]string(nil), db.hits...)
}

// zipHash computes the h1: hash of an in-memory module zip, the value a
// go.sum line records for it.
func zipHash(t TB, b []byte) string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]*zip.File{}
	var names []string
	for _, f := range zr.File {
		files[f.Name] = f
		names = append(names, f.Name)
	}
	h, err := dirhash.Hash1(names, func(name string) (io.ReadCloser, error) { return files[name].Open() })
	if err != nil {
		t.Fatal(err)
	}
	return h
}
