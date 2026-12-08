// Command semver-drift measures incompatible API changes between releases of
// Go modules and checks whether an upgrade touches symbols a project uses.
package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `semver-drift: API drift between Go module releases

Usage:
  semver-drift version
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
