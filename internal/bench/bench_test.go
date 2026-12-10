package bench

import (
	"reflect"
	"testing"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/sample"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

func ms(xs ...int) []time.Duration {
	out := make([]time.Duration, len(xs))
	for i, x := range xs {
		out[i] = time.Duration(x) * time.Millisecond
	}
	return out
}

func TestMedianAndP90ByHand(t *testing.T) {
	cases := []struct {
		name        string
		in          []time.Duration
		median, p90 time.Duration
	}{
		{"empty", nil, 0, 0},
		{"one", ms(7), 7 * time.Millisecond, 7 * time.Millisecond},
		// sorted 1 2 3 4 5 9 30 40 50 100, median (5+9)/2 = 7, p90 rank ceil(9) = 9th = 50
		{"ten", ms(30, 1, 100, 2, 50, 3, 40, 4, 9, 5), 7 * time.Millisecond, 50 * time.Millisecond},
		// sorted 10 20 30 40 50, median 30, p90 rank ceil(4.5) = 5th = 50
		{"five", ms(50, 10, 40, 20, 30), 30 * time.Millisecond, 50 * time.Millisecond},
		// 11 values 1..11, median 6th = 6, p90 rank ceil(9.9) = 10th = 10
		{"eleven", ms(11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1), 6 * time.Millisecond, 10 * time.Millisecond},
	}
	for _, c := range cases {
		if got := Median(c.in); got != c.median {
			t.Errorf("%s: median %v, want %v", c.name, got, c.median)
		}
		if got := P90(c.in); got != c.p90 {
			t.Errorf("%s: p90 %v, want %v", c.name, got, c.p90)
		}
	}
}

func TestMedianDoesNotSortTheCallersSlice(t *testing.T) {
	in := ms(3, 1, 2)
	Median(in)
	P90(in)
	if !reflect.DeepEqual(in, ms(3, 1, 2)) {
		t.Fatalf("input changed to %v", in)
	}
}

func TestMedianStagesIsPerStage(t *testing.T) {
	runs := []Stages{
		{Fetch: 1, Load: 30, Diff: 5, Total: 36},
		{Fetch: 9, Load: 10, Diff: 6, Total: 25},
		{Fetch: 2, Load: 20, Diff: 4, Total: 26},
	}
	// fetch 1 2 9 -> 2, load 10 20 30 -> 20, diff 4 5 6 -> 5, total 25 26 36 -> 26
	want := Stages{Fetch: 2, Load: 20, Diff: 5, Total: 26}
	if got := MedianStages(runs); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestSummarizeRows(t *testing.T) {
	cold := []Stages{{Fetch: 100, Load: 10, Diff: 1, Total: 111}, {Fetch: 300, Load: 30, Diff: 3, Total: 333}}
	cached := []Stages{{Fetch: 2, Load: 8, Diff: 1, Total: 11}, {Fetch: 4, Load: 20, Diff: 3, Total: 27}}
	rows := Summarize(cold, cached)
	if len(rows) != 8 {
		t.Fatalf("%d rows, want 8", len(rows))
	}
	// two values: median is the mean, p90 rank ceil(1.8) = 2nd = the larger one
	want := map[string][2]time.Duration{
		"fetch cold": {200, 300}, "fetch cached": {3, 4},
		"load cold": {20, 30}, "load cached": {14, 20},
		"diff cold": {2, 3}, "diff cached": {2, 3},
		"total cold": {222, 333}, "total cached": {19, 27},
	}
	for _, r := range rows {
		w, ok := want[r.Stage+" "+r.Cache]
		if !ok {
			t.Fatalf("unexpected row %+v", r)
		}
		if r.Median != w[0] || r.P90 != w[1] {
			t.Errorf("%s %s: median %v p90 %v, want %v %v", r.Stage, r.Cache, r.Median, r.P90, w[0], w[1])
		}
	}
}

func testSample() []sample.Module {
	return []sample.Module{
		{Module: "example.com/a", Pairs: []versions.Pair{
			{Old: "v1.0.0", New: "v1.1.0", Step: versions.Step("minor")},
			{Old: "v1.1.0", New: "v1.1.1", Step: versions.Step("patch")},
			{Old: "v1.1.1", New: "v1.2.0", Step: versions.Step("minor")},
		}},
		{Module: "example.com/b"}, // no pairs, nothing to pick
		{Module: "example.com/c", Pairs: []versions.Pair{
			{Old: "v0.1.0", New: "v0.2.0", Step: versions.Step("v0")},
			{Old: "v0.2.0", New: "v0.2.1", Step: versions.Step("v0")},
		}},
	}
}

func TestDrawSameSeedSamePairs(t *testing.T) {
	a := Draw(testSample(), 3, "issue-15")
	b := Draw(testSample(), 3, "issue-15")
	if len(a) != 3 || !reflect.DeepEqual(a, b) {
		t.Fatalf("draws differ or wrong size: %v %v", a, b)
	}
	seen := map[Pair]bool{}
	all := map[Pair]bool{}
	for _, m := range testSample() {
		for _, p := range m.Pairs {
			all[Pair{m.Module, p.Old, p.New, string(p.Step)}] = true
		}
	}
	for _, p := range a {
		if seen[p] {
			t.Fatalf("pair %v picked twice", p)
		}
		if !all[p] {
			t.Fatalf("pair %v is not in the sample", p)
		}
		seen[p] = true
	}
}

func TestDrawSmallerNIsAPrefixOfTheOrder(t *testing.T) {
	// picking 2 then 3 with the same seed: the 3 must contain the 2, the hash order does not change with n
	two := Draw(testSample(), 2, "s")
	three := Draw(testSample(), 3, "s")
	in := map[Pair]bool{}
	for _, p := range three {
		in[p] = true
	}
	for _, p := range two {
		if !in[p] {
			t.Fatalf("%v in the 2 pick but not the 3 pick", p)
		}
	}
}

func TestDrawCapsAtPoolSizeAndSortsForPrinting(t *testing.T) {
	got := Draw(testSample(), 100, "x")
	want := []Pair{
		{"example.com/a", "v1.0.0", "v1.1.0", "minor"},
		{"example.com/a", "v1.1.0", "v1.1.1", "patch"},
		{"example.com/a", "v1.1.1", "v1.2.0", "minor"},
		{"example.com/c", "v0.1.0", "v0.2.0", "v0"},
		{"example.com/c", "v0.2.0", "v0.2.1", "v0"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestDrawSeedChangesThePick(t *testing.T) {
	// with 5 pairs and 2 picked there are 10 possible picks; over 20 seeds at least two must differ
	first := Draw(testSample(), 2, "seed-0")
	for i := 1; i < 20; i++ {
		if !reflect.DeepEqual(Draw(testSample(), 2, "seed-"+string(rune('a'+i))), first) {
			return
		}
	}
	t.Fatal("20 seeds all gave the same pick")
}
