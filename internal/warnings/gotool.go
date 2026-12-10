package warnings

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// BuildEnv locks the go command down the same way surface does: no cgo, no toolchain download, no workspace
// and builds for linux, the platform kubernetes and so most of the sample targets
var BuildEnv = []string{"CGO_ENABLED=0", "GOTOOLCHAIN=local", "GOFLAGS=-mod=mod", "GOWORK=off", "GOOS=linux", "GOARCH=amd64"}

// GoCmd runs the go command in dir with the locked down environment, stdout and stderr together
func GoCmd(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), BuildEnv...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// Moved lists the modules other than mod whose selected version the upgrade changed
func Moved(before, after, mod string) []string {
	parse := func(s string) map[string]string {
		m := map[string]string{}
		for _, line := range strings.Split(s, "\n") {
			f := strings.Fields(line)
			if len(f) >= 2 && !strings.HasPrefix(f[0], "go:") {
				m[f[0]] = f[1]
			}
		}
		return m
	}
	b, a := parse(before), parse(after)
	var out []string
	for p, v := range a {
		if p != mod && b[p] != v {
			was := b[p]
			if was == "" {
				was = "none" // newly in the graph
			}
			out = append(out, p+"@"+was+".."+v)
		}
	}
	sort.Strings(out)
	return out
}

// Short keeps the first lines of a long go error, enough to read the reason
func Short(s string) string {
	var keep []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		if strings.HasPrefix(l, "go: downloading") || strings.TrimSpace(l) == "" {
			continue
		}
		keep = append(keep, l)
		if len(keep) == 3 {
			break
		}
	}
	return strings.Join(keep, " / ")
}

// CopyTree copies an extracted consumer so the go command can write to it, the extraction stays clean
func CopyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		if !d.Type().IsRegular() {
			return errors.New("not a regular file: " + rel) // extraction rejects links, this should not happen
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
}
