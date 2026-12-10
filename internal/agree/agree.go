// Package agree compares the study's verdicts with hand labels of release pairs.
package agree

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/csv"
	"fmt"
	"io"
	"sort"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/study"
)

// the two hand labels
const (
	Breaking   = "breaking"   // ordinary caller code written for old fails to build against new
	Compatible = "compatible" // no such caller code
)

// Header is the first line of data/labels.csv.
var Header = []string{"module", "old", "new", "step", "label", "note"}

// Label is one hand-labelled release pair.
type Label struct {
	Module string `json:"module"`
	Old    string `json:"old"`
	New    string `json:"new"`
	Step   string `json:"step"`
	Label  string `json:"label"`
	Note   string `json:"note"`
}

// Key is module@old..new, same key the report store uses.
func (l Label) Key() string { return l.Module + "@" + l.Old + ".." + l.New }

// ReadCSV reads labels and rejects rows the comparison cannot use.
func ReadCSV(r io.Reader) ([]Label, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = len(Header)
	recs, err := cr.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 || strings.Join(recs[0], ",") != strings.Join(Header, ",") {
		return nil, fmt.Errorf("first line must be %s", strings.Join(Header, ","))
	}
	seen := map[string]bool{}
	var out []Label
	for i, rec := range recs[1:] {
		line := i + 2 // header is line 1
		l := Label{Module: rec[0], Old: rec[1], New: rec[2], Step: rec[3], Label: rec[4], Note: strings.TrimSpace(rec[5])}
		switch {
		case l.Module == "" || l.Old == "" || l.New == "":
			return nil, fmt.Errorf("line %d: module, old and new are required", line)
		case l.Label != Breaking && l.Label != Compatible:
			return nil, fmt.Errorf("line %d: label %q, want %s or %s", line, l.Label, Breaking, Compatible)
		case l.Note == "": // every label has to say why
			return nil, fmt.Errorf("line %d: %s has no note", line, l.Key())
		case seen[l.Key()]:
			return nil, fmt.Errorf("line %d: %s listed twice", line, l.Key())
		}
		seen[l.Key()] = true
		out = append(out, l)
	}
	return out, nil
}

// WriteCSV writes labels with the header, in the given order.
func WriteCSV(w io.Writer, ls []Label) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(Header); err != nil {
		return err
	}
	for _, l := range ls {
		if err := cw.Write([]string{l.Module, l.Old, l.New, l.Step, l.Label, l.Note}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// Draw picks unlabelled pairs from a finished study, the same ones for the same seed.
func Draw(ms []study.Module, perVerdict, perModule int, seed string) []Label {
	type cand struct {
		l    Label
		rank uint64
	}
	pools := map[drift.Status][]cand{}
	for _, m := range ms {
		for _, p := range m.Pairs {
			if !p.Step.Promised() { // v0 has no promise to check
				continue
			}
			if p.Status != drift.StatusBreaking && p.Status != drift.StatusCompatible { // unknown has nothing to agree with
				continue
			}
			l := Label{Module: m.Module, Old: p.Old, New: p.New, Step: string(p.Step)}
			h := sha256.Sum256([]byte(seed + " " + l.Key())) // order is a hash so nobody picks pairs by hand
			pools[p.Status] = append(pools[p.Status], cand{l, binary.BigEndian.Uint64(h[:8])})
		}
	}
	var out []Label
	for _, st := range []drift.Status{drift.StatusBreaking, drift.StatusCompatible} { // same number from each verdict
		pool := pools[st]
		sort.Slice(pool, func(i, j int) bool { return pool[i].rank < pool[j].rank })
		per := map[string]int{}
		n := 0
		for _, c := range pool {
			if n == perVerdict {
				break
			}
			if per[c.l.Module] == perModule { // cap so grpc and ginkgo dont fill the sample
				continue
			}
			per[c.l.Module]++
			n++
			out = append(out, c.l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Module != out[j].Module {
			return out[i].Module < out[j].Module
		}
		return semver.Compare(out[i].Old, out[j].Old) < 0
	})
	return out
}

// Pair is one labelled pair next to the tool's verdict.
type Pair struct {
	Label
	Tool         drift.Status   `json:"tool"`                   // compatible, breaking or unknown
	Incompatible int            `json:"incompatible_changes"`   // apidiff's count
	Changes      []drift.Change `json:"changes,omitempty"`      // only kept for disagreements
	Missing      bool           `json:"not_in_study,omitempty"` // pair not found in study.json
}

// Agrees says whether the tool and the label say the same thing.
func (p Pair) Agrees() bool {
	return (p.Tool == drift.StatusBreaking) == (p.Label.Label == Breaking)
}

// Rate is k of n with a 95% wilson interval.
type Rate struct {
	K    int     `json:"k"`
	N    int     `json:"n"`
	Rate float64 `json:"rate"`
	Low  float64 `json:"ci95_low"`
	High float64 `json:"ci95_high"`
}

func rate(k, n int) Rate {
	r := Rate{K: k, N: n}
	if n > 0 {
		r.Rate = float64(k) / float64(n)
		r.Low, r.High = study.Wilson(k, n)
	}
	return r
}

// Result is the whole comparison.
type Result struct {
	Labelled int `json:"labelled"`
	Compared int `json:"compared"` // labelled pairs the tool gave a verdict for
	// the 2x2 table, tool verdict first
	BothBreaking   int `json:"tool_breaking_label_breaking"`
	OverWarn       int `json:"tool_breaking_label_compatible"`
	Missed         int `json:"tool_compatible_label_breaking"`
	BothCompatible int `json:"tool_compatible_label_compatible"`

	Agreement     Rate    `json:"agreement"`
	Kappa         float64 `json:"cohen_kappa"`
	FlaggedBreak  Rate    `json:"label_breaking_given_tool_breaking"`     // of pairs the tool flags, how many really break callers
	ClearedCompat Rate    `json:"label_compatible_given_tool_compatible"` // of pairs the tool clears, how many really are fine

	Disagreements []Pair `json:"disagreements"`
	Skipped       []Pair `json:"skipped"` // unknown verdict or not in the study
}

// Compare joins labels with study verdicts and counts agreement.
func Compare(ls []Label, ms []study.Module) *Result {
	idx := map[string]study.Pair{}
	for _, m := range ms {
		for _, p := range m.Pairs {
			idx[m.Module+"@"+p.Old+".."+p.New] = p
		}
	}
	res := &Result{Labelled: len(ls), Disagreements: []Pair{}, Skipped: []Pair{}}
	for _, l := range ls {
		sp, ok := idx[l.Key()]
		p := Pair{Label: l, Tool: sp.Status, Incompatible: sp.Incompatible}
		if !ok {
			p.Missing = true
			res.Skipped = append(res.Skipped, p)
			continue
		}
		if sp.Status != drift.StatusBreaking && sp.Status != drift.StatusCompatible {
			res.Skipped = append(res.Skipped, p)
			continue
		}
		res.Compared++
		toolBreak, labelBreak := sp.Status == drift.StatusBreaking, l.Label == Breaking
		switch {
		case toolBreak && labelBreak:
			res.BothBreaking++
		case toolBreak:
			res.OverWarn++
		case labelBreak:
			res.Missed++
		default:
			res.BothCompatible++
		}
		if !p.Agrees() {
			p.Changes = sp.Changes
			res.Disagreements = append(res.Disagreements, p)
		}
	}
	n := res.Compared
	res.Agreement = rate(res.BothBreaking+res.BothCompatible, n)
	res.FlaggedBreak = rate(res.BothBreaking, res.BothBreaking+res.OverWarn)
	res.ClearedCompat = rate(res.BothCompatible, res.BothCompatible+res.Missed)
	res.Kappa = kappa(res.BothBreaking, res.OverWarn, res.Missed, res.BothCompatible)
	return res
}

// kappa is cohens kappa for a 2x2 table: agreement beyond what chance gives
func kappa(bb, bc, cb, cc int) float64 {
	n := float64(bb + bc + cb + cc)
	if n == 0 {
		return 0
	}
	po := float64(bb+cc) / n                            // observed agreement
	toolB, labelB := float64(bb+bc)/n, float64(bb+cb)/n // share each side calls breaking
	pe := toolB*labelB + (1-toolB)*(1-labelB)           // agreement if the two were independent
	if pe == 1 {
		return 1 // both sides gave one answer for everything
	}
	return (po - pe) / (1 - pe)
}
