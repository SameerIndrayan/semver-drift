package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// indexLines is a small feed, the server pages it like index.golang.org with an inclusive since
var indexLines = []string{
	`{"Path":"example.com/other","Version":"v0.1.0","Timestamp":"2026-12-01T00:00:01Z"}`,
	`{"Path":"example.com/a","Version":"v1.1.1","Timestamp":"2026-12-01T00:00:02Z"}`,
	`{"Path":"example.com/a","Version":"v1.3.0-rc.1","Timestamp":"2026-12-01T00:00:02Z"}`,
	`{"Path":"example.com/other","Version":"v0.2.0","Timestamp":"2026-12-01T00:00:03Z"}`,
	`{"Path":"example.com/a","Version":"v1.3.0","Timestamp":"2026-12-01T00:00:04Z"}`,
	`{"Path":"example.com/c","Version":"v0.1.0","Timestamp":"2026-12-01T00:00:05Z"}`,
}

func indexServer(t *testing.T) (*httptest.Server, *[]string) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		since, err := time.Parse(time.RFC3339Nano, r.URL.Query().Get("since"))
		if err != nil {
			http.Error(w, "bad since", 400)
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		asked = append(asked, r.URL.Query().Get("since"))
		n := 0
		for _, l := range indexLines {
			var e struct{ Timestamp time.Time }
			json.Unmarshal([]byte(l), &e)
			if e.Timestamp.Before(since) || n == limit {
				continue
			}
			fmt.Fprintln(w, l)
			n++
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &asked
}

func watchSample(t *testing.T) string {
	p := filepath.Join(t.TempDir(), "releases.json")
	body := `[
 {"module":"example.com/a","license":"MIT","releases":[{"version":"v1.0.0"},{"version":"v1.1.0"},{"version":"v1.2.0"}],"pairs":[],"retractions":0},
 {"module":"example.com/c","license":"","releases":[],"pairs":[],"retractions":0}
]`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestWatchPrintsNewPairs(t *testing.T) {
	srv, asked := indexServer(t)
	var out, errb bytes.Buffer
	code := run([]string{"watch", "-since", "2026-12-01", "-limit", "3", "-index", srv.URL, "-sample", watchSample(t)}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d, stderr %s", code, errb.String())
	}
	// limit 3 worked by hand
	// since :00 -> other@0.1.0 a@1.1.1 a@1.3.0-rc.1, full, cursor :02
	// since :02 -> the two :02 lines skipped, other@0.2.0, full, cursor :03
	// since :03 -> other@0.2.0 skipped, a@1.3.0 c@0.1.0, full, cursor :05
	// since :05 -> c@0.1.0 skipped, short page, done: 4 pages 6 versions
	// a had 1.0.0 1.1.0 1.2.0, gains 1.1.1 (back port) and 1.3.0, rc.1 is a pre release
	// c gains its first release so there is nothing to pair it with
	want := `index since 2026-12-01T00:00:00Z: 4 pages, 6 versions, 3 new releases of sampled modules

new pairs: 3
  example.com/a  v1.1.0..v1.1.1  patch  2026-12-01T00:00:02Z
  example.com/a  v1.1.1..v1.2.0  minor  2026-12-01T00:00:02Z
  example.com/a  v1.2.0..v1.3.0  minor  2026-12-01T00:00:04Z

sample pairs split by a back port: 1
  example.com/a  v1.1.0..v1.2.0  minor

new releases with nothing to pair with: 1
  example.com/c  v0.1.0  2026-12-01T00:00:05Z

next run: -since 2026-12-01T00:00:05Z
`
	if out.String() != want {
		t.Errorf("output\n%s\nwant\n%s", out.String(), want)
	}
	if got := strings.Join(*asked, " "); got != "2026-12-01T00:00:00Z 2026-12-01T00:00:02Z 2026-12-01T00:00:03Z 2026-12-01T00:00:05Z" {
		t.Errorf("since values asked %s", got)
	}
}

func TestWatchJSONAndRelativeSince(t *testing.T) {
	srv, asked := indexServer(t)
	defer func(f func() time.Time) { now = f }(now)
	now = func() time.Time { return time.Date(2026, 12, 1, 0, 0, 4, 0, time.UTC) }
	var out, errb bytes.Buffer
	code := run([]string{"watch", "-since", "1s", "-json", "-index", srv.URL, "-sample", watchSample(t)}, &out, &errb)
	if code != 0 {
		t.Fatalf("exit %d, stderr %s", code, errb.String())
	}
	// 1s before :04 is :03, one page of 3 lines under the default limit: other@0.2.0 a@1.3.0 c@0.1.0
	var r struct {
		Since, Next string
		Pages, Seen int
		Pairs       []struct{ Module, Old, New, Step string }
		Replaced    []struct{ Module, Old, New string }
		Unpaired    []struct{ Path, Version string }
	}
	if err := json.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatal(err, out.String())
	}
	if r.Since != "2026-12-01T00:00:03Z" || r.Next != "2026-12-01T00:00:05Z" || r.Pages != 1 || r.Seen != 3 {
		t.Errorf("since %s next %s pages %d seen %d", r.Since, r.Next, r.Pages, r.Seen)
	}
	if len(r.Pairs) != 1 || r.Pairs[0].Old != "v1.2.0" || r.Pairs[0].New != "v1.3.0" || r.Pairs[0].Step != "minor" {
		t.Errorf("pairs %+v", r.Pairs)
	}
	if len(r.Replaced) != 0 || len(r.Unpaired) != 1 || r.Unpaired[0].Path != "example.com/c" {
		t.Errorf("replaced %+v unpaired %+v", r.Replaced, r.Unpaired)
	}
	if len(*asked) != 1 {
		t.Errorf("asked %v", *asked)
	}
}

func TestWatchErrors(t *testing.T) {
	srv, _ := indexServer(t)
	smp := watchSample(t)
	for _, tc := range []struct {
		args []string
		msg  string
	}{
		{[]string{"watch"}, "Usage:"},
		{[]string{"watch", "-since", "yesterday", "-sample", smp}, "want RFC 3339"},
		{[]string{"watch", "-since", "2026-12-01", "-limit", "5000", "-sample", smp}, "Usage:"},
		{[]string{"watch", "-since", "2026-12-01", "-sample", filepath.Join(t.TempDir(), "none.json")}, "no such file"},
		// limit 2: since :02 gives a@1.1.1 again and rc.1, a full page on one timestamp
		{[]string{"watch", "-since", "2026-12-01", "-limit", "2", "-index", srv.URL, "-sample", smp}, "raise -limit"},
	} {
		var out, errb bytes.Buffer
		if code := run(tc.args, &out, &errb); code != 2 || !strings.Contains(errb.String(), tc.msg) {
			t.Errorf("%v: exit %d stderr %q, want 2 and %q", tc.args, code, errb.String(), tc.msg)
		}
	}
}
