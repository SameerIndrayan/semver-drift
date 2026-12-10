# Data

All data in this repository is either real public metadata fetched by
`cmd/fetchdata`, or a small synthetic fixture that is labelled as such.
No module source code is committed.

## Real data

| Source | URL | What is used | Terms |
|---|---|---|---|
| Go module proxy | https://proxy.golang.org (protocol: https://go.dev/ref/mod#goproxy-protocol) | version lists (`/@v/list`), `go.mod` files (`/@v/<v>.mod`); source zips are downloaded at analysis time into a local cache and never committed | Public service of the Go project, under the Google Privacy Policy and the proxy's terms at https://proxy.golang.org/privacy. Each module's source keeps its own licence. |
| deps.dev API v3 | https://api.deps.dev/v3/systems/go/packages/{name} and `.../versions/{version}` | publication time of each version, licence identifiers of the latest release | deps.dev documents its data as CC-BY 4.0 (attribution: deps.dev, Google). The documentation pages are rendered client-side and I could not re-read the statement from a script on the retrieval date; check https://docs.deps.dev before redistributing. |
| Go module index | https://index.golang.org/index | not used yet (planned for watching new releases) | Public service of the Go project. |

Retrieval date of the committed extract: 2026-12-08 (UTC), recorded in
`data/sample/rule.json`.

### The sample (`data/sample/`)

Selection rule (also in `data/sample/rule.json`): the modules are the
**direct** requirements (lines without `// indirect`) in the `go.mod` of
`k8s.io/kubernetes v1.31.0`, excluding paths that start with `k8s.io/` or
`sigs.k8s.io/` (Kubernetes' own modules). This is mechanical: anyone can
rerun it and get the same list. It is a sample of modules one large project
depends on, not a random sample of the Go ecosystem.

For each module, `releases.json` holds:

- `releases`: tagged releases from the proxy, sorted by semver, with
  pre-releases, pseudo-versions, `+incompatible` versions and versions
  retracted in the latest `go.mod` removed, and only versions whose major
  matches the module path (`/vN`, gopkg.in `.vN`) kept. `published` comes from deps.dev
  and is missing when deps.dev has no record of that version.
- `pairs`: each consecutive pair of releases, labelled `patch`, `minor` or
  `v0` (see docs/HOW_IT_WORKS.md).
- `license`: SPDX identifiers deps.dev reports for the latest release, joined
  with `AND`; empty when deps.dev reports none.
- `retractions`: how many releases were dropped because they are retracted.

Counts produced by `go run ./cmd/fetchdata` on the retrieval date: 76 modules,
68 of them with at least one tagged release, 2437 releases, 40 retracted
releases dropped, and 2369 consecutive pairs (704 patch, 581 minor, 1084 v0).
14 releases have no deps.dev publication time and 9 modules have no licence
recorded on deps.dev.

To refresh:

```
go run ./cmd/fetchdata -out data/sample
```

The fetch takes a few minutes; responses are cached under `.cache/dl`.

### Warning measurement (`data/results/warnings.*`)

Derived from the sample by `cmd/warnings`: consumer `go.mod` files of
consecutive releases (from the proxy), compiler error lines and the
symbols changed. No consumer or dependency source is committed; error
messages quote at most one line of code each, and file paths are made
relative to the module or the module cache.

### Evaluation (`data/eval/consumers.json`, `data/results/eval.*`)

`consumers.json` pins 17 open-source projects at a release, with the
publication time the proxy reports (rule: newest release before
2024-07-01, projects picked by hand, see docs/HOW_IT_WORKS.md section 12).
`cmd/eval` writes the results: per upgrade the versions `go get` selected,
every module it moved, the incompatible-change counts, the reported lines
with the changed symbols, and the compiler error lines. No project or
dependency source is committed; error messages quote at most one line,
and paths are relative to the project or the module cache.

## Real fixtures

- `internal/versions/testdata/proxy/` - unchanged proxy version lists and
  go.mod files of eight sampled modules, copied from the download cache on
  the retrieval date. The release lists expected from them were written out
  by hand; see the README in that directory.

## Synthetic fixtures (not real data)

- `testdata/fixtures/shapes/` - two hand-written releases of a made-up module
  `example.com/shapes`, with the expected change list worked out by hand in
  its README. Used by the diff tests.
- `testdata/fixtures/broken/` - a made-up module that does not type-check,
  used to test that such releases are reported as `unknown`.
