// package bench picks release pairs for the timing benchmark and sums up the
// per stage times as median and p90
package bench

import (
	"crypto/sha256"
	"encoding/binary"
	"math"
	"sort"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"golang.org/x/mod/semver"
)

// Pair is one release pair to time
type Pair struct {
	Module string
	Old    string
	New    string
	Step   string
}

// Draw picks n pairs out of every consecutive pair in the sample the same
// ones for the same seed and sample
func Draw(ms []sample.Module, n int, seed string) []Pair {
	type cand struct {
		p    Pair
		rank uint64
	}
	var pool []cand
	for _, m := range ms {
		for _, p := range m.Pairs {
			bp := Pair{Module: m.Module, Old: p.Old, New: p.New, Step: string(p.Step)}
			h := sha256.Sum256([]byte(seed + " " + bp.Module + "@" + bp.Old + ".." + bp.New)) // hash order so nobody picks pairs by hand
			pool = append(pool, cand{bp, binary.BigEndian.Uint64(h[:8])})
		}
	}
	sort.Slice(pool, func(i, j int) bool { return pool[i].rank < pool[j].rank })
	if n > len(pool) {
		n = len(pool)
	}
	out := make([]Pair, 0, n)
	for _, c := range pool[:n] {
		out = append(out, c.p)
	}
	sort.SliceStable(out, func(i, j int) bool { // print order only, the pick is already done
		if out[i].Module != out[j].Module {
			return out[i].Module < out[j].Module
		}
		return semver.Compare(out[i].Old, out[j].Old) < 0
	})
	return out
}

// Stages is where the time of one analysis went
type Stages struct {
	Fetch time.Duration
	Load  time.Duration
	Diff  time.Duration
	Total time.Duration // wall time of the whole call, a bit more than the three added up
}

// Median is the middle value the mean of the two middle ones for an even count
func Median(xs []time.Duration) time.Duration {
	if len(xs) == 0 {
		return 0
	}
	s := sorted(xs)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// P90 is the nearest rank 90th percentile the smallest value with at least
// 90 percent of the values at or below it always one of the measured values
func P90(xs []time.Duration) time.Duration {
	if len(xs) == 0 {
		return 0
	}
	s := sorted(xs)
	k := int(math.Ceil(0.9*float64(len(s)))) - 1 // rank ceil(0.9 n), zero based
	return s[k]
}

func sorted(xs []time.Duration) []time.Duration {
	s := append([]time.Duration(nil), xs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	return s
}

// MedianStages takes the median of each stage on its own over repeated runs
// of one pair so one slow load does not drag the fetch number with it
func MedianStages(runs []Stages) Stages {
	return Stages{
		Fetch: Median(pick(runs, func(s Stages) time.Duration { return s.Fetch })),
		Load:  Median(pick(runs, func(s Stages) time.Duration { return s.Load })),
		Diff:  Median(pick(runs, func(s Stages) time.Duration { return s.Diff })),
		Total: Median(pick(runs, func(s Stages) time.Duration { return s.Total })),
	}
}

// Row is one line of the summary table a stage cold or cached over all pairs
type Row struct {
	Stage  string
	Cache  string
	Median time.Duration
	P90    time.Duration
}

// Summarize turns one Stages per pair (cold and cached lists in the same
// pair order) into median and p90 rows per stage
func Summarize(cold, cached []Stages) []Row {
	stages := []struct {
		name string
		get  func(Stages) time.Duration
	}{
		{"fetch", func(s Stages) time.Duration { return s.Fetch }},
		{"load", func(s Stages) time.Duration { return s.Load }},
		{"diff", func(s Stages) time.Duration { return s.Diff }},
		{"total", func(s Stages) time.Duration { return s.Total }},
	}
	var rows []Row
	for _, st := range stages {
		for _, c := range []struct {
			name string
			runs []Stages
		}{{"cold", cold}, {"cached", cached}} {
			xs := pick(c.runs, st.get)
			rows = append(rows, Row{Stage: st.name, Cache: c.name, Median: Median(xs), P90: P90(xs)})
		}
	}
	return rows
}

func pick(runs []Stages, get func(Stages) time.Duration) []time.Duration {
	xs := make([]time.Duration, len(runs))
	for i, r := range runs {
		xs[i] = get(r)
	}
	return xs
}
