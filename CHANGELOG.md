# Changelog

All notable changes to this project are written down here. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the
project uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `docs/WORKED_EXAMPLE.md`: one upgrade of the `meter` fixture followed
  by hand through the diff, the semver verdict, the usage list, the
  impact join, the `go build` check and the Wilson intervals, linked from
  the README. A test fails if its outputs or numbers stop matching the code
  or `data/results/eval.json`.

### Fixed

- `diff` with the versions reversed (`v1.1.0 v1.0.0`) printed a BREAKING
  report with the step "invalid", exited 1 and kept the report in the
  store; with the same version twice it printed COMPATIBLE and exited 0.
  Short forms such as `v1.2` and build metadata such as `v1.0.0+meta`
  were sent to the proxy and came back UNKNOWN with exit 3, as if a
  download had failed. All of these are now usage errors: `diff` exits 2
  and `/api/v1/diff` answers 400 `bad_request`, before anything is
  downloaded or stored.

## [1.0.0] - 2026-12-10

The first stable release. What 1.0.0 promises: the `semver-drift`
commands, their flags, exit codes and `-json` output, and the local API
under `/api/v1` as `openapi.yaml` describes it. A later 1.x release keeps
them working; removing or changing one of them means 2.0.0. The Go
packages are all under `internal/`, so there is no importable Go API to
promise.

### Added

- Release builds: pushing a `v*` tag runs `.github/workflows/release.yml`,
  which runs the Go and extension tests, builds `semver-drift` for
  linux/amd64, darwin/arm64 and windows/amd64 (`go run ./cmd/release`),
  checks the linux binary prints the tag, and attaches the archives, the
  zipped extension (`semver-drift-extension_1.0.0.zip`, only
  `manifest.json` and `src/`), `SHA256SUMS` and this changelog section to
  a GitHub release. `cmd/release` refuses a tag that is not the newest
  version here or not the version in `extension/manifest.json`.

- The README Results show the study's findings table (breaking share of
  v1+ patch, v1+ minor and v0 pairs with Wilson intervals, unknowns by
  reason), checked by a test against `data/results/study.json`.

- README sections "What I learned" and "Next steps": what the study,
  the hand labels, the warning measurement and the evaluation showed, the
  apidiff alias crash and its cost, the limits of type-level analysis, and
  next steps tied to a Results number each. A test fails if either section
  uses a number the Results section does not print.

### Changed

- `semver-drift version` prints `semver-drift v1.0.0`, and the extension
  manifest says 1.0.0 (it said 0.2.0, which matched neither release).

## [0.1.0] - 2026-12-10

The first tagged version: everything built so far, from the first commit
on 2026-12-07 to the `watch` command.

### Added

- `semver-drift watch -since 2026-12-08` reads index.golang.org from a
  time (RFC 3339, a date or a duration like `48h`) and prints the release
  pairs of sampled modules that `data/sample` does not have yet, with the
  step and when the index saw them, plus sample pairs a back port split
  in two (`-json` for JSON, `-max-pages` to cap the read). The README
  shows a real run: 253,993 versions in 128 pages, 13 new pairs.

- `cmd/bench -sample data/sample/releases.json -pairs 30 -seed issue-15`
  draws release pairs by seed from the whole sample and prints fetch,
  load, diff and total time per pair, with the median and p90 of each
  stage cold and cached (`make bench-sample`). The README Results show two
  runs of 30 pairs with the command and machine; the offline fixture run
  stays the default and still runs in CI.

- The README opens with a screenshot of the side panel on zap's
  pkg.go.dev page and a GIF of `impact` on cobra v1.9.1 next to the
  `go build` errors after the real pflag upgrade. Both come from
  `scripts/readme_images.sh` (`make readme-images`), which loads the
  unpacked extension into headless Chrome and records the commands as
  they run.

- New `cmd/eval` (`make eval`): applies each upgrade of the pinned
  open-source projects in `data/eval/consumers.json` with `go get` in a
  temp copy, runs `go build` before and after (no tests, cgo off), and
  writes `data/results/eval.md` and `eval.json`: precision and recall of
  `impact` per upgrade and per line, a raw diff baseline, and every wrong
  case. Compiler errors count for a reported line in the same statement.

- New `cmd/warnings` (`make warnings`): for real dependency upgrades of the
  sample modules (each bump their next release made, applied alone), runs
  `go build` before and after and writes `data/results/warnings.md` and
  `warnings.json`: incompatible changes in the raw diff against the ones
  usage matching keeps, and every compiler error line matching did not
  report. Finished cases are kept so a rerun resumes; `-fresh` measures
  again.

- New `impact <module>@<version> [dir]` command: diffs the version your
  go.mod requires against the proposed one and prints only the
  incompatible changes that touch a symbol your code uses, one line per
  place with file:line:col. Exit 1 if a used symbol breaks (a CI gate for
  upgrades), 3 if the diff is unknown or a package does not type-check, 0
  otherwise. Takes the `diff` flags plus `-json` and `-tests`; refuses
  downgrades.

- New `usage [dir]` command: type-checks your module and lists every
  symbol of another module it references, one line per place with
  file:line:col, module and version. Promoted fields and methods (with the
  embedded field they go through), method values and expressions, generic
  instances (with their type arguments) and aliases (with the alias name)
  are resolved to the defining symbol. `-json`, `-tests` for _test.go
  files; exit 3 if a package does not type-check.

- New `cmd/agree` (`go run ./cmd/agree`, or `make agree`): compares the
  study verdicts with the hand labels in `data/labels.csv` and writes
  `data/results/agreement.md` and `agreement.json` (2x2 table, agreement
  with a 95% interval, Cohen's kappa, every disagreement with its note).
  `-draw` prints a seeded, per-verdict sample of pairs to label.

- New `cmd/study` (`go run ./cmd/study`, or `make study`): analyses every
  v1+ patch, v1+ minor and v0 pair of `data/sample`, writes
  `data/results/study.json` and the findings table `data/results/study.md`
  (break share per step with a 95% interval, the range if every unknown
  pair were compatible or breaking, module counts, unknown pairs by
  reason). A pair that fails because the network did waits until the
  proxy answers again (`-wait-network`, up to 30 minutes) and is analysed
  again; pairs still failing get up to 3 more passes at the end
  (`-retries`).

- New `history <module>` command: reads the module's release list,
  analyses every consecutive pair (at most `-jobs`, default 4, at a time)
  and prints a timeline with the step, verdict and incompatible changes of
  each pair and totals per step, or JSON with `-json`. Exit 1 if any pair
  is breaking, else 3 if any is unknown. `-depsdev off` skips publication
  dates and the licence.

- `diff` and `serve` keep every compatible or breaking report on disk
  (`<cache>/reports`, `-store DIR` to move it, `-store off` to disable). A
  pair analysed before, by any process, is answered from its file; the
  server's history shows stored results after a restart. A damaged file is
  analysed again and replaced. Unknown results are not stored.

- `diff` and `serve` verify every downloaded zip against the Go checksum
  database (sum.golang.org by default, `-sumdb` or `GOSUMDB` to change it,
  `off` to disable; `GONOSUMDB`/`GOPRIVATE` modules are skipped). A hash
  mismatch or an unreachable database makes the pair `unknown` (exit 3)
  with the reason in the report.

- `diff <module> <old> <new>`: downloads both releases from the module
  proxy, extracts them with path, symlink and size checks, type-checks
  them with go/packages and lists the incompatible and compatible API
  changes from apidiff, as text or JSON (`-json`). Exit 0 compatible, 1
  incompatible changes, 3 unknown (a release could not be downloaded or
  type-checked), 2 usage error.

- `serve`: a local HTTP API bound to loopback, with origin and Host
  checks, described in `openapi.yaml`, that answers module history and
  pair diffs for the browser extension.

- A Manifest V3 browser extension that shows a module's release timeline
  on pkg.go.dev from the local API, tested with node:test.

- `cmd/fetchdata` and the committed sample in `data/sample`: release
  histories of the direct dependencies of Kubernetes v1.31.0 from the
  module proxy and deps.dev.

- `cmd/bench`: cold and cached timings of fetch, load and diff on an
  offline fixture pair; it runs in CI.

### Changed

- The README starts with the GitHub Actions status badge of `ci.yml`
  and points at this changelog.

- `semver-drift version` prints `semver-drift v0.1.0` instead of
  `semver-drift dev`; a test keeps it equal to the newest version heading
  here.

- The README architecture diagram and table now cover every package in
  `internal/` (study, agree, warnings, eval, report and testproxy were
  missing), grouped by what each part does; a test fails when a package is
  left out. docs/HOW_IT_WORKS.md has two new sections: how the packages fit
  together, and the matching, precision, recall and Wilson interval worked
  by hand on real cases from the eval run (caddy with cel-go, grpc-gateway
  with protobuf's `MaxVersion`).

- The extension moved from a box inside the pkg.go.dev page to the Chrome
  side panel (toolbar button, Chrome 116 or later). It follows the active
  tab, starts on the version in the page URL or the newest breaking
  release, and lists the removed and changed symbols of the picked release
  grouped by package, with the added ones counted. It says when the
  server is not running, when the module is not in the sample and when no
  pair of a sampled module is analysed yet.

- Local API: `GET /api/v1/history/stored?module=` returns every pair of a
  module that has a stored report, with its changes and totals, for
  modules outside the sample too, without analysing anything (503
  `store_off` under `-store off`). `GET /api/v1/impact?dir=&module=&to=`
  answers like `impact -json` plus `affected`, for projects inside a
  directory given to the new `serve -projects` flag (403
  `project_not_allowed` otherwise, also when no `-projects` is given).
  `/diff` now sends `[]` and `{}` instead of `null`. `openapi.yaml` is
  version 0.2.0 with closed objects and required fields, and contract
  tests check every handler response against it.

### Fixed

- Release lists and pairs are now built per module path: tags from another
  major (a v4 tag under a `/v5` path, v3 under `gopkg.in/yaml.v2`) and
  `+incompatible` tags under a `/vN` path are never counted as releases.

- apidiff panicked on Go 1.23 type aliases (testify releases): alias
  nodes are turned off, a panic makes the pair `unknown` instead of
  crashing, and a change apidiff repeats is counted once.

[Unreleased]: https://github.com/SameerIndrayan/semver-drift/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/SameerIndrayan/semver-drift/compare/v0.1.0...v1.0.0
[0.1.0]: https://github.com/SameerIndrayan/semver-drift/releases/tag/v0.1.0
