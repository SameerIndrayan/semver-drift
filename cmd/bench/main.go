// Command bench measures how long semver-drift takes to analyse one release
// pair, with a cold cache (download, extract, type-check, diff) and with a
// warm cache (sources already on disk; type-check and diff again).
//
//	go run ./cmd/bench               # offline: the hand-written fixture pair
//	go run ./cmd/bench -real         # real releases from proxy.golang.org
//
// Cold runs use a fresh semver-drift cache, but dependencies of the analysed
// module are resolved through the normal Go module cache, which is shared
// between runs; the first run on a machine is therefore slower than "cold".
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/testproxy"
)

type pair struct{ module, old, new string }

var realPairs = []pair{
	{"github.com/spf13/cobra", "v1.7.0", "v1.8.0"},
	{"github.com/stretchr/testify", "v1.8.4", "v1.9.0"},
	{"github.com/stretchr/testify", "v1.9.0", "v1.10.0"},
	{"github.com/stretchr/testify", "v1.10.0", "v1.11.0"},
	{"github.com/stretchr/testify", "v1.11.1", "v1.12.0"},
	{"gopkg.in/yaml.v3", "v3.0.0", "v3.0.1"},
}

type tb struct{ cleanups []func() }

func (t *tb) Helper()           {}
func (t *tb) Fatal(args ...any) { log.Fatal(args...) }
func (t *tb) Cleanup(f func())  { t.cleanups = append(t.cleanups, f) }
func (t *tb) close() {
	for _, f := range t.cleanups {
		f()
	}
}

func main() {
	real := flag.Bool("real", false, "use real modules from proxy.golang.org")
	reps := flag.Int("n", 5, "warm repetitions per pair")
	flag.Parse()

	work, err := os.MkdirTemp("", "semver-drift-bench-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(work)

	baseURL := "https://proxy.golang.org"
	pairs := realPairs
	if !*real {
		t := &tb{}
		defer t.close()
		fx := filepath.Join("testdata", "fixtures", "shapes")
		srv := testproxy.New(t, "example.com/shapes", []testproxy.Release{
			{Version: "v1.0.0", Dir: filepath.Join(fx, "v1.0.0"), Time: time.Now()},
			{Version: "v1.1.0", Dir: filepath.Join(fx, "v1.1.0"), Time: time.Now()},
		})
		baseURL = srv.URL
		pairs = []pair{{"example.com/shapes", "v1.0.0", "v1.1.0"}}
	}

	fmt.Println("| module | pair | step | status | incompatible | cold (ms) | warm median (ms) |")
	fmt.Println("|---|---|---|---|---:|---:|---:|")
	var colds, warms []float64
	ctx := context.Background()
	for i, p := range pairs {
		cache := filepath.Join(work, fmt.Sprint(i))
		newAnalyzer := func() *analyze.Analyzer {
			c := proxy.New(filepath.Join(cache, "dl"))
			c.BaseURL = baseURL
			return analyze.New(c, cache)
		}
		t0 := time.Now()
		rep, _, err := newAnalyzer().Diff(ctx, p.module, p.old, p.new)
		if err != nil {
			log.Fatal(err)
		}
		cold := ms(time.Since(t0))
		var ws []float64
		for r := 0; r < *reps; r++ {
			// A new analyzer has an empty in-process cache, so this measures
			// extraction reuse + type-checking + diff, without the network.
			t1 := time.Now()
			if _, _, err := newAnalyzer().Diff(ctx, p.module, p.old, p.new); err != nil {
				log.Fatal(err)
			}
			ws = append(ws, ms(time.Since(t1)))
		}
		warm := median(ws)
		colds, warms = append(colds, cold), append(warms, warm)
		fmt.Printf("| %s | %s..%s | %s | %s | %d | %.0f | %.0f |\n",
			p.module, p.old, p.new, rep.Step, rep.Status, len(rep.Breaking()), cold, warm)
	}
	fmt.Printf("\npairs: %d, median cold: %.0f ms, median warm: %.0f ms, warm runs per pair: %d\n",
		len(pairs), median(colds), median(warms), *reps)
}

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}
