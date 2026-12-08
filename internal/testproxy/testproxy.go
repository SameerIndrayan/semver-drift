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

// Server is a running fake proxy. Hits counts requests per URL path.
type Server struct {
	*httptest.Server
	Hits map[string]int
}

// New serves the given releases of module path.
func New(t TB, path string, releases []Release) *Server {
	t.Helper()
	files := map[string][]byte{}
	var list []string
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
	}
	files["/"+path+"/@v/list"] = []byte(strings.Join(list, "\n") + "\n")
	s := &Server{Hits: map[string]int{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Hits[r.URL.Path]++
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
