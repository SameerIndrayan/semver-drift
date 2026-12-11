package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/SameerIndrayan/semver-drift/internal/warnings"
)

// localGo is the version of the go command on PATH, like 1.23.4
func localGo() (string, error) {
	out, err := exec.Command("go", "env", "GOVERSION").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOVERSION: %w", err)
	}
	v := strings.TrimPrefix(strings.TrimSpace(string(out)), "go")
	if v == "" {
		v = strings.TrimPrefix(runtime.Version(), "go")
	}
	return v, nil
}

// goGet runs go get, without -mod=mod which go get does not need, everything else locked down as for the build
func goGet(ctx context.Context, dir, arg string) (string, error) {
	return goRun(ctx, dir, []string{"GOFLAGS="}, "get", arg)
}

// goRun runs the go command with the locked down env and the extra settings after it, which win
func goRun(ctx context.Context, dir string, extra []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(append(os.Environ(), warnings.BuildEnv...), extra...) // later entries win in exec
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// listM reads go list -m all into module -> version, the main module has no version
func listM(s string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		switch {
		case len(f) == 0, strings.HasPrefix(f[0], "go:"):
			continue
		case len(f) >= 4 && f[2] == "=>": // replaced, the left version is the one in the build list
			out[f[0]] = f[1]
		case len(f) >= 2:
			out[f[0]] = f[1]
		default:
			out[f[0]] = "" // main module
		}
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
