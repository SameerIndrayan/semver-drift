// Package surface loads the exported API of one module release: the
// type-checked packages that other modules can import.
package surface

import (
	"fmt"
	"go/types"
	"os"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Surface is the importable API of one module release.
type Surface struct {
	Module   string
	Version  string
	Packages []*types.Package
	// Errors lists load and type errors. A release with errors must be
	// reported as "unknown", never as compatible, because a package that
	// did not type-check may be missing symbols.
	Errors []string
}

// OK reports whether every package loaded without errors.
func (s *Surface) OK() bool { return len(s.Errors) == 0 && len(s.Packages) > 0 }

// Load type-checks every importable package in the module rooted at dir.
//
// The environment is locked down because the source is untrusted: cgo is
// off (no C compiler runs), the go command must not switch toolchains,
// workspaces are ignored, and only `go list` runs, so no code from the
// module is executed. Dependencies are resolved through the module proxy
// into the normal module cache.
func Load(dir, modPath, version string) (*Surface, error) {
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedTypes | packages.NeedImports | packages.NeedDeps,
		Dir:  dir,
		Env: append(os.Environ(),
			"CGO_ENABLED=0",
			"GOWORK=off",
			"GOTOOLCHAIN=local",
			"GOFLAGS=-mod=mod",
		),
		Tests: false,
	}
	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return nil, fmt.Errorf("load %s@%s: %w", modPath, version, err)
	}
	s := &Surface{Module: modPath, Version: version}
	for _, p := range pkgs {
		if !Importable(modPath, p.PkgPath) || p.Name == "main" {
			continue
		}
		for _, e := range p.Errors {
			s.Errors = append(s.Errors, e.Error())
		}
		if p.Types != nil && len(p.Errors) == 0 {
			s.Packages = append(s.Packages, p.Types)
		}
	}
	sort.Slice(s.Packages, func(i, j int) bool { return s.Packages[i].Path() < s.Packages[j].Path() })
	return s, nil
}

// Importable reports whether pkgPath, a package inside module modPath, can be
// imported by other modules: it must not be under an internal directory or a
// vendor directory, and must belong to the module.
func Importable(modPath, pkgPath string) bool {
	if pkgPath != modPath && !strings.HasPrefix(pkgPath, modPath+"/") {
		return false
	}
	for _, elem := range strings.Split(strings.TrimPrefix(pkgPath, modPath), "/") {
		if elem == "internal" || elem == "vendor" || elem == "testdata" {
			return false
		}
	}
	return true
}
