package watch

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

// Report is one watch run, what the cli prints
type Report struct {
	Result
	Changes
	Unpaired []Entry `json:"unpaired"` // new releases that are in no new pair, like a module's first release
}

// NewReport puts a feed read and its matches together
func NewReport(res Result, ch Changes) Report {
	inPair := map[string]bool{}
	for _, p := range ch.Pairs {
		inPair[p.Module+"@"+p.Old] = true
		inPair[p.Module+"@"+p.New] = true
	}
	r := Report{Result: res, Changes: ch, Unpaired: []Entry{}}
	for _, e := range ch.Releases {
		if !inPair[e.Path+"@"+e.Version] {
			r.Unpaired = append(r.Unpaired, e)
		}
	}
	return r
}

// Text prints the report for people
func Text(w io.Writer, r Report) error {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
	fmt.Fprintf(tw, "index since %s: %d pages, %d versions, %d new releases of sampled modules\n", stamp(r.Since), r.Pages, r.Seen, len(r.Releases))
	if r.Partial {
		fmt.Fprintf(tw, "stopped at the page cap, the feed goes on after %s\n", stamp(r.Next))
	}
	fmt.Fprintf(tw, "\nnew pairs: %d\n", len(r.Pairs))
	for _, p := range r.Pairs {
		fmt.Fprintf(tw, "  %s\t%s..%s\t%s\t%s\n", p.Module, p.Old, p.New, p.Step, stamp(p.Published))
	}
	if len(r.Replaced) > 0 {
		fmt.Fprintf(tw, "\nsample pairs split by a back port: %d\n", len(r.Replaced))
		for _, p := range r.Replaced {
			fmt.Fprintf(tw, "  %s\t%s..%s\t%s\n", p.Module, p.Old, p.New, p.Step)
		}
	}
	if len(r.Unpaired) > 0 {
		fmt.Fprintf(tw, "\nnew releases with nothing to pair with: %d\n", len(r.Unpaired))
		for _, e := range r.Unpaired {
			fmt.Fprintf(tw, "  %s\t%s\t%s\n", e.Path, e.Version, stamp(e.Timestamp))
		}
	}
	fmt.Fprintf(tw, "\nnext run: -since %s\n", stamp(r.Next))
	return tw.Flush()
}

// JSON prints the report as one indented object
func JSON(w io.Writer, r Report) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}
