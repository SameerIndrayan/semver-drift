// Package testproxy serves directories of Go source as a module proxy, for
// offline tests of the download -> extract -> load -> diff path.
package testproxy

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// TB is the part of testing.TB the fake proxy uses, so that the benchmark
// command can use it outside of tests too.
type TB interface {
	Helper()
	Fatal(args ...any)
	Cleanup(func())
}

// Release is one version of a module, served from a source directory.
type Release struct {
	Version string
	Dir     string
	Time    time.Time
}

// Server is a running fake proxy. GoSum holds, per "path@version", the
// go.sum line of each served zip, for building a matching SumDB.
type Server struct {
	*httptest.Server
	GoSum map[string]string

	mu   sync.Mutex
	hits map[string]int // requests per URL path
}

// Hits returns how many requests were made for one URL path.
func (s *Server) Hits(path string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits[path]
}

// TotalHits returns the number of requests made so far.
func (s *Server) TotalHits() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, h := range s.hits {
		n += h
	}
	return n
}

// New serves the given releases of module path.
func New(t TB, path string, releases []Release) *Server {
	t.Helper()
	files := map[string][]byte{}
	var list []string
	gosum := map[string]string{}
	for _, r := range releases {
		list = append(list, r.Version)
		base := "/" + path + "/@v/" + r.Version
		info, _ := json.Marshal(map[string]any{"Version": r.Version, "Time": r.Time})
		files[base+".info"] = info
		gomod, err := os.ReadFile(filepath.Join(r.Dir, "go.mod"))
		if err != nil {
			t.Fatal(err)
		}
		files[base+".mod"] = gomod
		files[base+".zip"] = zipDir(t, r.Dir, path+"@"+r.Version+"/")
		gosum[path+"@"+r.Version] = path + " " + r.Version + " " + zipHash(t, files[base+".zip"]) + "\n"
	}
	files["/"+path+"/@v/list"] = []byte(strings.Join(list, "\n") + "\n")
	s := &Server{hits: map[string]int{}, GoSum: gosum}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.hits[r.URL.Path]++
		s.mu.Unlock()
		b, ok := files[r.URL.Path]
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(s.Close)
	return s
}

func zipDir(t TB, dir, prefix string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		w, err := zw.Create(prefix + filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		_, err = w.Write(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}
