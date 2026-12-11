package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/eval"
	"github.com/SameerIndrayan/semver-drift/internal/study"
)

var workedExample = filepath.Join("..", "..", "docs", "WORKED_EXAMPLE.md")

// docOutputs returns the fenced blocks that follow an <!-- output: name --> marker
func docOutputs(t *testing.T, doc string) map[string]string {
	t.Helper()
	blocks := map[string]string{}
	for _, m := range regexp.MustCompile("<!-- output: (\\w+) -->\n```\n((?s).*?)```").FindAllStringSubmatch(doc, -1) {
		blocks[m[1]] = m[2] // block text with its last newline
	}
	return blocks
}

func readWorkedExample(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(workedExample)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// every output block in the doc must be what the commands print now on the impact fixture
func TestWorkedExampleOutputs(t *testing.T) {
	doc := readWorkedExample(t)
	blocks := docOutputs(t, doc)
	fl := meterFlags(t)
	cmds := []struct {
		name string
		args []string
		code int // exit code the doc talks about
	}{
		{"diff", append(append([]string{"diff"}, fl...), "example.com/meter", "v1.0.0", "v1.1.0"), 1},
		{"usage", []string{"usage", impactApp}, 0},
		{"impact", append(append([]string{"impact"}, fl...), "example.com/meter@v1.1.0", impactApp), 1},
	}
	if len(blocks) != len(cmds) {
		t.Fatalf("doc has %d output blocks, want %d", len(blocks), len(cmds))
	}
	for _, c := range cmds {
		var out, errb bytes.Buffer
		code := run(c.args, &out, &errb)
		t.Logf("%s exit %d\n%s", c.name, code, out.String()) // shows up with -v so a reader can compare
		if code != c.code {
			t.Errorf("%s exit %d, want %d: %s", c.name, code, c.code, errb.String())
		}
		got := strings.TrimRight(out.String(), "\n") + "\n" // the block ends in one newline
		if blocks[c.name] != got {
			t.Errorf("doc block %q is stale\ndoc:\n%s\nreal:\n%s", c.name, blocks[c.name], got)
		}
	}
}

// the wilson steps in the doc worked out by hand, then checked against study.Wilson
func TestWorkedExampleWilson(t *testing.T) {
	doc := readWorkedExample(t)
	for _, c := range []struct {
		k, n         int
		den, center  float64 // hand values from the doc to 4 places
		half, lo, hi float64
		printed      string // what the doc and readme print
	}{
		{4, 4, 1.9604, 0.7551, 0.2449, 0.5101, 1, "51.0% to 100%"},
		{5, 11, 1.3492, 0.4663, 0.2536, 0.2127, 0.7199, "21.3% to 72.0%"},
		{5, 5, 1.7683, 0.7828, 0.2172, 0.5655, 1, "56.6% to 100%"},
	} {
		const z = 1.96 // the doc rounds z to 1.96
		p := float64(c.k) / float64(c.n)
		n := float64(c.n)
		den := 1 + z*z/n
		center := (p + z*z/(2*n)) / den
		half := z / den * math.Sqrt(p*(1-p)/n+z*z/(4*n*n))
		near := func(what string, got, want float64) {
			if math.Abs(got-want) > 0.0002 { // a 4 place hand value can be off by rounding only
				t.Errorf("%d/%d %s = %.4f, doc says %.4f", c.k, c.n, what, got, want)
			}
		}
		near("den", den, c.den)
		near("center", center, c.center)
		near("half", half, c.half)
		lo, hi := study.Wilson(c.k, c.n) // the code with the exact z
		near("low", lo, c.lo)
		near("high", hi, c.hi)
		pct := fmt.Sprintf("%.1f%% to %.0f%%", 100*lo, 100*hi)
		if hi < 1 {
			pct = fmt.Sprintf("%.1f%% to %.1f%%", 100*lo, 100*hi) // 72.0 keeps its decimal
		}
		if pct != c.printed || !strings.Contains(doc, c.printed) {
			t.Errorf("%d/%d interval %q, doc should print %q", c.k, c.n, pct, c.printed)
		}
	}
}

// the step 7 table must be the per upgrade table in data/results/eval.json
func TestWorkedExampleEvalTable(t *testing.T) {
	doc := readWorkedExample(t)
	b, err := os.ReadFile(filepath.Join("..", "..", "data", "results", "eval.json"))
	if err != nil {
		t.Fatal(err)
	}
	var o eval.Output
	if err := json.Unmarshal(b, &o); err != nil {
		t.Fatal(err)
	}
	c := o.Summary.Build
	for _, want := range []string{
		fmt.Sprintf("| `impact` warns | %d (TP) | %d (FP) |", c.TP, c.FP),
		fmt.Sprintf("| `impact` silent | %d (FN) | %d (TN) |", c.FN, c.TN),
		fmt.Sprintf("%d + %d + %d + %d = %d.", c.TP, c.FP, c.FN, c.TN, o.Summary.Measured),
		fmt.Sprintf("precision = %d / %d = %.1f%%", c.Precision.K, c.Precision.N, 100*c.Precision.Rate),
		fmt.Sprintf("recall = %d / %d = %.0f%%", c.Recall.K, c.Recall.N, 100*c.Recall.Rate),
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("doc lacks %q", want)
		}
	}
	if c.TP+c.FP+c.FN+c.TN != o.Summary.Measured {
		t.Errorf("table adds to %d, measured %d", c.TP+c.FP+c.FN+c.TN, o.Summary.Measured)
	}
}
