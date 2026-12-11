// Package versions orders module versions and labels each upgrade step with
// the semantic-versioning promise that applies to it.
package versions

import (
	"fmt"
	"sort"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// Step is the kind of version bump between two consecutive releases.
type Step string

const (
	// StepPatch is vX.Y.Z -> vX.Y.Z' with X >= 1: no API change is allowed.
	StepPatch Step = "patch"
	// StepMinor is vX.Y -> vX.Y' with X >= 1: only additions are allowed.
	StepMinor Step = "minor"
	// StepMajor is vX -> vX' : anything may change (and Go requires a new
	// module path for v2 and later, so this is rare inside one path).
	StepMajor Step = "major"
	// StepV0 is any step where the old version is v0.x.y: semver makes no
	// compatibility promise before v1.0.0.
	StepV0 Step = "v0"
	// StepPrerelease is any step that starts or ends at a pre-release or
	// pseudo-version. Excluded from the study.
	StepPrerelease Step = "prerelease"
	// StepInvalid means one side is not a valid semantic version or the
	// pair is not in increasing order.
	StepInvalid Step = "invalid"
)

// Promised reports whether semver promises backward compatibility for the
// step, i.e. whether an incompatible change in it is a violation.
func (s Step) Promised() bool { return s == StepPatch || s == StepMinor }

// Classify labels the upgrade old -> new.
func Classify(old, new string) Step {
	if !semver.IsValid(old) || !semver.IsValid(new) || semver.Compare(old, new) >= 0 {
		return StepInvalid
	}
	if IsPrerelease(old) || IsPrerelease(new) {
		return StepPrerelease
	}
	if semver.Major(old) == "v0" {
		return StepV0
	}
	if semver.Major(old) != semver.Major(new) {
		return StepMajor
	}
	if semver.MajorMinor(old) != semver.MajorMinor(new) {
		return StepMinor
	}
	return StepPatch
}

// CheckUpgrade returns an error unless old -> new is a pair the tool can
// compare: both full canonical versions as the proxy serves them and new
// strictly newer than old.
func CheckUpgrade(old, new string) error {
	for _, v := range []string{old, new} {
		if !semver.IsValid(v) {
			return fmt.Errorf("versions must be semantic versions like v1.2.3, got %q", v)
		}
		if semver.Canonical(v) != v {
			return fmt.Errorf("version %q is not a full release version, use %s", v, semver.Canonical(v)) // v1.2 and v1.2.0+meta pass IsValid but the proxy has no zip for them
		}
	}
	switch c := semver.Compare(old, new); {
	case c == 0:
		return fmt.Errorf("old and new are both %s, there is no upgrade to compare", old)
	case c > 0:
		return fmt.Errorf("%s is newer than %s, give the older version first", old, new) // reversed the removals would read as breaking
	}
	return nil
}

// IsPrerelease reports whether v is a pre-release or a pseudo-version
// (pseudo-versions are a kind of pre-release in semver terms).
func IsPrerelease(v string) bool {
	return semver.Prerelease(v) != "" || module.IsPseudoVersion(v)
}

// IsIncompatible reports whether v carries the +incompatible build suffix
// that the go command adds to v2+ tags of modules without a /vN path.
func IsIncompatible(v string) bool {
	return semver.Build(v) == "+incompatible"
}

// Releases returns the tagged releases of module path from a raw proxy
// version list, sorted in increasing semver order. Dropped are: invalid or
// non-canonical strings, pre-releases, pseudo-versions, +incompatible
// versions, duplicates, versions that match one of the retractions, and
// versions whose major does not belong to the path (see InPath). A path that
// is not a valid module path has no releases.
func Releases(path string, list []string, retracted []Retraction) []string {
	seen := map[string]bool{}
	var out []string
	for _, v := range list {
		v = strings.TrimSpace(v)
		if v == "" || !semver.IsValid(v) || semver.Canonical(v) != v {
			continue
		}
		if IsPrerelease(v) || !InPath(path, v) || seen[v] {
			continue
		}
		if isRetracted(v, retracted) {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return semver.Compare(out[i], out[j]) < 0 })
	return out
}

// Pair is one upgrade between consecutive releases.
type Pair struct {
	Old  string `json:"old"`
	New  string `json:"new"`
	Step Step   `json:"step"`
}

// Pairs returns each consecutive pair of a sorted release list of module
// path with its step (see ClassifyIn).
func Pairs(path string, releases []string) []Pair {
	var out []Pair
	for i := 1; i < len(releases); i++ {
		out = append(out, Pair{Old: releases[i-1], New: releases[i], Step: ClassifyIn(path, releases[i-1], releases[i])})
	}
	return out
}

// ClassifyIn labels the upgrade old -> new of module path. It is Classify
// with one more rule: if either version cannot be a release of the path
// (a v4 tag under a /v5 path, v3 under gopkg.in/yaml.v2, any +incompatible
// version) the step is StepInvalid, because the two versions are not on one
// compatibility line.
func ClassifyIn(path, old, new string) Step {
	if !InPath(path, old) || !InPath(path, new) {
		return StepInvalid
	}
	return Classify(old, new)
}

// InPath reports whether v can be a release of module path in the study's
// sense: its major matches the path (MatchesPath) and it is not an
// +incompatible version.
func InPath(path, v string) bool {
	return MatchesPath(path, v) && !IsIncompatible(v)
}

// Retraction is a closed interval of retracted versions [Low, High].
type Retraction struct {
	Low, High string
}

// ParseRetractions reads the retract directives from a go.mod file. A go.mod
// that fails to parse yields no retractions and the parse error.
func ParseRetractions(gomod []byte) ([]Retraction, error) {
	f, err := modfile.ParseLax("go.mod", gomod, nil)
	if err != nil {
		return nil, err
	}
	var out []Retraction
	for _, r := range f.Retract {
		out = append(out, Retraction{Low: r.Low, High: r.High})
	}
	return out, nil
}

func isRetracted(v string, rs []Retraction) bool {
	for _, r := range rs {
		if semver.Compare(r.Low, v) <= 0 && semver.Compare(v, r.High) <= 0 {
			return true
		}
	}
	return false
}

// MajorSuffix returns the /vN suffix of a module path ("" for v0/v1 paths),
// e.g. "github.com/x/y/v3" -> "v3". gopkg.in paths use ".vN".
func MajorSuffix(path string) string {
	_, pathMajor, ok := module.SplitPathVersion(path)
	if !ok {
		return ""
	}
	return strings.TrimLeft(pathMajor, "/.")
}

// MatchesPath reports whether version v may be published under module path,
// by the go command's rules: a /v3 path only carries v3.x.y versions, a
// gopkg.in/name.v3 path likewise, and a plain path carries v0 and v1 plus
// v2+ versions marked +incompatible. +incompatible is only legal on a plain
// path (module.CheckPathMajor alone accepts v5.0.0+incompatible under /v5),
// and a string that is not a valid module path matches nothing.
func MatchesPath(path, v string) bool {
	if module.CheckPath(path) != nil {
		return false
	}
	_, pathMajor, ok := module.SplitPathVersion(path)
	if !ok {
		return false
	}
	if IsIncompatible(v) && pathMajor != "" {
		return false
	}
	return module.CheckPathMajor(v, pathMajor) == nil
}
