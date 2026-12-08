package report

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/versions"
)

func sample() *drift.Report {
	return &drift.Report{
		Module: "example.com/m", Old: "v1.0.0", New: "v1.0.1", Step: versions.StepPatch, Status: drift.StatusBreaking,
		Changes: []drift.Change{
			{Package: "example.com/m", Symbol: "F", Kind: drift.KindRemoved, Breaking: true, Message: "removed"},
			{Package: "example.com/m/sub", Symbol: "T.X", Kind: drift.KindAdded, Message: "added"},
		},
	}
}

func TestText(t *testing.T) {
	var b bytes.Buffer
	if err := Text(&b, sample()); err != nil {
		t.Fatal(err)
	}
	want := `example.com/m v1.0.0 -> v1.0.1 (patch step): BREAKING
  semver promise broken: a patch release must not remove or change exported API
Incompatible (1):
  - F: removed
Compatible (1):
  - sub.T.X: added
`
	if b.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	var b bytes.Buffer
	if err := JSON(&b, sample()); err != nil {
		t.Fatal(err)
	}
	var back drift.Report
	if err := json.Unmarshal(b.Bytes(), &back); err != nil {
		t.Fatal(err)
	}
	if back.Status != drift.StatusBreaking || back.Changes[1].Package != "example.com/m/sub" {
		t.Errorf("round trip: %+v", back)
	}
}
