// Command agree compares hand labels in data/labels.csv with the study's verdicts.
//
//	go run ./cmd/agree                 # writes data/results/agreement.md and .json
//	go run ./cmd/agree -draw > new.csv # the pairs to label, picked by seed
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/SameerIndrayan/semver-drift/internal/agree"
	"github.com/SameerIndrayan/semver-drift/internal/report"
	"github.com/SameerIndrayan/semver-drift/internal/study"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("agree", flag.ContinueOnError)
	fs.SetOutput(stderr)
	studyPath := fs.String("study", filepath.Join("data", "results", "study.json"), "study output with every pair's verdict")
	labelsPath := fs.String("labels", filepath.Join("data", "labels.csv"), "hand labels")
	out := fs.String("out", filepath.Join("data", "results"), `directory for agreement.md and agreement.json ("" prints only)`)
	draw := fs.Bool("draw", false, "print the pairs to label as csv instead of comparing")
	perVerdict := fs.Int("n", 20, "with -draw: pairs per tool verdict")
	perModule := fs.Int("per-module", 2, "with -draw: at most this many pairs of one verdict from one module")
	seed := fs.String("seed", "issue-6", "with -draw: seed for the pick")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || *perVerdict < 1 || *perModule < 1 {
		fs.Usage()
		return 2
	}
	fail := func(err error) int {
		fmt.Fprintln(stderr, "agree:", err)
		return 2
	}

	b, err := os.ReadFile(*studyPath)
	if err != nil {
		return fail(err)
	}
	var res study.Result
	if err := json.Unmarshal(b, &res); err != nil {
		return fail(fmt.Errorf("%s: %w", *studyPath, err))
	}
	if *draw {
		if err := agree.WriteCSV(stdout, agree.Draw(res.Modules, *perVerdict, *perModule, *seed)); err != nil {
			return fail(err)
		}
		return 0
	}

	f, err := os.Open(*labelsPath)
	if err != nil {
		return fail(err)
	}
	labels, err := agree.ReadCSV(f)
	f.Close()
	if err != nil {
		return fail(fmt.Errorf("%s: %w", *labelsPath, err))
	}
	r := agree.Compare(labels, res.Modules)

	if *out != "" {
		if err := os.MkdirAll(*out, 0o755); err != nil {
			return fail(err)
		}
		if err := writeFile(filepath.Join(*out, "agreement.json"), func(w io.Writer) error { return report.JSON(w, r) }); err != nil {
			return fail(err)
		}
		if err := writeFile(filepath.Join(*out, "agreement.md"), func(w io.Writer) error { return agree.Markdown(w, r) }); err != nil {
			return fail(err)
		}
	}
	if err := agree.Markdown(stdout, r); err != nil {
		return fail(err)
	}
	return 0
}

func writeFile(path string, write func(io.Writer) error) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := write(f); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
