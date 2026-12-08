// Command fetchdata rebuilds the committed study sample in data/sample from
// the Go module proxy and deps.dev. It downloads only metadata (version
// lists, go.mod files, publication times, licence identifiers), never
// module source.
//
//	go run ./cmd/fetchdata -out data/sample
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/sample"
)

func main() {
	out := flag.String("out", filepath.Join("data", "sample"), "output directory")
	cache := flag.String("cache", filepath.Join(".cache", "dl"), "HTTP cache directory")
	srcMod := flag.String("source", "k8s.io/kubernetes", "module whose go.mod defines the sample")
	srcVer := flag.String("source-version", "v1.31.0", "pinned version of the source module")
	flag.Parse()

	rule := sample.Rule{
		SourceModule:  *srcMod,
		SourceVersion: *srcVer,
		Exclude:       []string{"k8s.io/", "sigs.k8s.io/"},
		Description: "Direct (not // indirect) requirements of the source module's go.mod at the pinned version, " +
			"excluding module paths with the listed prefixes (the source project's own ecosystem).",
		RetrievedAt: time.Now().UTC().Format("2006-01-02"),
	}
	c := proxy.New(*cache)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()

	mods, err := sample.Select(ctx, c, rule)
	if err != nil {
		log.Fatal(err)
	}
	var hist []sample.Module
	for i, m := range mods {
		h := sample.History(ctx, c, m)
		fmt.Fprintf(os.Stderr, "[%d/%d] %s: %d releases %s\n", i+1, len(mods), m, len(h.Releases), h.Error)
		hist = append(hist, h)
	}
	if err := sample.Validate(hist); err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	write(filepath.Join(*out, "rule.json"), rule)
	write(filepath.Join(*out, "releases.json"), hist)
	fmt.Fprintf(os.Stderr, "steps: %v\n", sample.StepCounts(hist))
}

func write(path string, v any) {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
		log.Fatal(err)
	}
}
