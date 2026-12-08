// Command semver-drift measures incompatible API changes between releases of
// Go modules and checks whether an upgrade touches symbols a project uses.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/analyze"
	"github.com/SameerIndrayan/semver-drift/internal/drift"
	"github.com/SameerIndrayan/semver-drift/internal/proxy"
	"github.com/SameerIndrayan/semver-drift/internal/report"
)

const usage = `semver-drift: API drift between Go module releases

Usage:
  semver-drift diff [flags] <module> <old-version> <new-version>
  semver-drift version

Exit status of diff: 0 compatible, 1 incompatible changes, 3 unknown
(a release could not be downloaded or type-checked), 2 usage error.

Flags:
  -json          print the report as JSON
  -cache DIR     download and extraction cache (default: user cache dir)
  -proxy URL     module proxy (default https://proxy.golang.org)
  -timeout DUR   overall time limit (default 5m)
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "diff":
		return runDiff(args[1:], stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, "semver-drift dev")
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

type common struct {
	cache   string
	proxy   string
	timeout time.Duration
}

func (c *common) register(fs *flag.FlagSet) {
	fs.StringVar(&c.cache, "cache", defaultCache(), "cache directory")
	fs.StringVar(&c.proxy, "proxy", "https://proxy.golang.org", "module proxy URL")
	fs.DurationVar(&c.timeout, "timeout", 5*time.Minute, "overall time limit")
}

func (c *common) analyzer() *analyze.Analyzer {
	client := proxy.New(filepath.Join(c.cache, "dl"))
	client.BaseURL = c.proxy
	return analyze.New(client, c.cache)
}

func defaultCache() string {
	if d, err := os.UserCacheDir(); err == nil {
		return filepath.Join(d, "semver-drift")
	}
	return ".cache"
}

func runDiff(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c common
	c.register(fs)
	asJSON := fs.Bool("json", false, "print JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 3 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
	defer cancel()
	r, _, err := c.analyzer().Diff(ctx, fs.Arg(0), fs.Arg(1), fs.Arg(2))
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	if *asJSON {
		err = report.JSON(stdout, r)
	} else {
		err = report.Text(stdout, r)
	}
	if err != nil {
		fmt.Fprintln(stderr, "semver-drift:", err)
		return 2
	}
	switch r.Status {
	case drift.StatusBreaking:
		return 1
	case drift.StatusUnknown:
		return 3
	}
	return 0
}
