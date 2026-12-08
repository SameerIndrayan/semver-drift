package fetch

import (
	"archive/zip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name string
	body string
	mode os.FileMode
}

func writeZip(t *testing.T, entries []entry) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "m.zip")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		} else {
			h.SetMode(0o644)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(e.body))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	return p
}

const pfx = "example.com/m@v1.0.0/"

func TestExtractGoodModule(t *testing.T) {
	z := writeZip(t, []entry{
		{name: pfx + "go.mod", body: "module example.com/m\n"},
		{name: pfx + "a.go", body: "package m\n"},
		{name: pfx + "sub/b.go", body: "package sub\n"},
	})
	dest := t.TempDir()
	res, err := Extract(z, "example.com/m", "v1.0.0", dest, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Dir != filepath.Join(dest, "example.com", "m@v1.0.0") || res.Files != 3 {
		t.Errorf("result = %+v", res)
	}
	if !strings.HasPrefix(res.Hash, "h1:") {
		t.Errorf("hash = %q", res.Hash)
	}
	b, err := os.ReadFile(filepath.Join(res.Dir, "sub", "b.go"))
	if err != nil || string(b) != "package sub\n" {
		t.Errorf("sub/b.go = %q, %v", b, err)
	}
	// Second call reuses the completed extraction.
	res2, err := Extract(z, "example.com/m", "v1.0.0", dest, Limits{})
	if err != nil || res2.Files != 3 || res2.Hash != res.Hash {
		t.Errorf("reuse = %+v, %v", res2, err)
	}
}

func TestExtractSynthesizesGoMod(t *testing.T) {
	z := writeZip(t, []entry{{name: pfx + "a.go", body: "package m\n"}})
	res, err := Extract(z, "example.com/m", "v1.0.0", t.TempDir(), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(res.Dir, "go.mod"))
	if string(b) != "module example.com/m\n" {
		t.Errorf("go.mod = %q", b)
	}
}

func TestExtractRejects(t *testing.T) {
	cases := map[string][]entry{
		"traversal":       {{name: pfx + "../../evil.go", body: "x"}},
		"inner traversal": {{name: pfx + "a/../../evil.go", body: "x"}},
		"wrong prefix":    {{name: "example.com/other@v1.0.0/a.go", body: "x"}},
		"absolute":        {{name: "/etc/passwd", body: "x"}},
		"backslash":       {{name: pfx + "a\\..\\evil.go", body: "x"}},
		"symlink":         {{name: pfx + "link", body: "/etc/passwd", mode: os.ModeSymlink | 0o777}},
		"case duplicate":  {{name: pfx + "README", body: "a"}, {name: pfx + "readme", body: "b"}},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			dest := t.TempDir()
			_, err := Extract(writeZip(t, entries), "example.com/m", "v1.0.0", dest, Limits{})
			if !errors.Is(err, ErrUnsafe) {
				t.Fatalf("err = %v, want ErrUnsafe", err)
			}
			// Nothing may be left outside a temp dir that is cleaned up.
			if _, err := os.Stat(filepath.Join(dest, "example.com", "m@v1.0.0")); err == nil {
				t.Error("module dir created for rejected zip")
			}
		})
	}
}

func TestExtractSizeLimits(t *testing.T) {
	big := strings.Repeat("a", 1000)
	z := writeZip(t, []entry{{name: pfx + "a.go", body: big}, {name: pfx + "b.go", body: big}})
	if _, err := Extract(z, "example.com/m", "v1.0.0", t.TempDir(),
		Limits{MaxFiles: 10, MaxTotalBytes: 1500, MaxFileBytes: 1000}); !errors.Is(err, ErrUnsafe) {
		t.Errorf("total limit: err = %v", err)
	}
	if _, err := Extract(z, "example.com/m", "v1.0.0", t.TempDir(),
		Limits{MaxFiles: 10, MaxTotalBytes: 5000, MaxFileBytes: 999}); !errors.Is(err, ErrUnsafe) {
		t.Errorf("file limit: err = %v", err)
	}
	if _, err := Extract(z, "example.com/m", "v1.0.0", t.TempDir(),
		Limits{MaxFiles: 1, MaxTotalBytes: 5000, MaxFileBytes: 1000}); !errors.Is(err, ErrUnsafe) {
		t.Errorf("count limit: err = %v", err)
	}
	if _, err := Extract(z, "example.com/m", "v1.0.0", t.TempDir(),
		Limits{MaxFiles: 2, MaxTotalBytes: 2000, MaxFileBytes: 1000}); err != nil {
		t.Errorf("exactly at limits: %v", err)
	}
}

func TestExtractCorruptZip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.zip")
	os.WriteFile(p, []byte("this is not a zip file"), 0o644)
	if _, err := Extract(p, "example.com/m", "v1.0.0", t.TempDir(), Limits{}); err == nil {
		t.Fatal("corrupt zip accepted")
	}
}

// The expected value was worked out by hand with shell tools:
//
//	sha256("module example.com/m\n") = 535ed2ad...cc1bacac (hex)
//	manifest = "535ed2ade678415f99d527a5f1eefafeb70243486ec430dbd3578048cc1bacac  example.com/m@v1.0.0/go.mod\n"
//	h1 = "h1:" + base64(sha256(manifest))
func TestHashMatchesHandComputedH1(t *testing.T) {
	z := writeZip(t, []entry{{name: pfx + "go.mod", body: "module example.com/m\n"}})
	got, err := Hash(z)
	if err != nil {
		t.Fatal(err)
	}
	const want = "h1:yJwNngL0tCKlmRg8yireic46hRGohEbhwD/WSE0Ax3I="
	if got != want {
		t.Errorf("Hash = %s, want %s", got, want)
	}
	res, err := Extract(z, "example.com/m", "v1.0.0", t.TempDir(), Limits{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Hash != want {
		t.Errorf("Extract hash = %s, want %s", res.Hash, want)
	}
}
