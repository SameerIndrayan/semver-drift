# Design: semver-drift

## Problem
Go developers upgrade dependencies trusting that minor and patch releases will not break their code. When a release does remove or change an exported symbol, the usual signal is a failed build after the upgrade. A raw API diff also over-warns, because most changed symbols are ones a given project never calls.

semver-drift answers two questions. First, how often do minor and patch releases of a fixed, documented sample of popular Go modules make incompatible API changes? Second, for your own go.mod, does a proposed upgrade touch a symbol your code actually uses, and at which file and line?

It is a Go CLI and library with tagged releases. A local HTTP API serves the results to a JavaScript browser extension, which shows a module's release-by-release break history beside its pkg.go.dev page. The predictions are checked against what the Go compiler really does after the upgrade.

The API comparison itself comes from golang.org/x/exp/apidiff, and the README says so. The project's own work is release fetching and caching, matching changes to the symbols a project uses, the HTTP API, the extension and the evaluation. It also states what type-level analysis cannot see, such as behaviour changes with the same signature.

Target roles: Software engineering, back-end, full-stack, platform, infrastructure and developer-tools internships that ask for Go, JavaScript and API work.

## Data (real, public)
- Go module proxy (version lists, release timestamps, go.mod files and source zips; no key): https://proxy.golang.org/github.com/spf13/cobra/@v/list (Each module's source keeps its own licence. Record it per sampled module and do not redistribute source; commit only derived symbol-change records.)
- deps.dev API v3 (package versions, licences, dependency information; no key): https://api.deps.dev/v3/systems/go/packages/github.com%2Fspf13%2Fcobra (Generated data is CC-BY 4.0 per the deps.dev documentation; verify the terms at build time and attribute.)
- Go module index (feed of published module versions; no key): https://index.golang.org/index?limit=100 (Public service of the Go project, subject to Google's terms; used only for version metadata.)

Project type: cli-or-library-package

## Architecture
browser-extension; UI: browser-extension-panel; stack: Go (standard library net/http, go/types, go/packages), golang.org/x/exp/apidiff, golang.org/x/mod (semver, module, zip), JavaScript (Manifest V3 browser extension, no framework, loaded unpacked), REST/JSON API with an OpenAPI description, SVG for the release timeline, Go testing and node:test, GitHub Actions with tagged releases

## Modules
- proxy: client for the module proxy and deps.dev with on-disk cache, checksums, timeouts, rate limiting and retry with backoff
- fetch: safe zip extraction into an isolated cache; downloaded code is type-checked and never run (cgo off, no go generate, no tests from dependencies)
- surface: load the exported API of each release with go/packages and go/types
- drift: compare consecutive releases with apidiff, classify as removed, signature changed, type changed or added, and label by semver step (patch, minor, v0)
- usage: find every dependency symbol a user's project references, with file and line
- impact: intersect usage with changes for a proposed upgrade; output text, JSON and a CI exit code
- server: localhost HTTP API with endpoints for module history, release diff and upgrade impact
- extension: content script and side panel on pkg.go.dev showing the break timeline and per-release symbol changes
- study: reproducible run over a committed module list with a stated selection rule, writing the findings table
- eval: apply real upgrades to pinned open-source consumer projects, compile them, and compare compiler errors with the predictions
- docs/HOW_IT_WORKS.md: semver rules, what counts as incompatible, the matching method and its blind spots

## Results to measure
- Share of patch and minor releases (v1 and later) with at least one incompatible exported change, reported separately from v0 releases, with the module and release counts
- Precision and recall of 'this upgrade breaks your build' against actual compile results on pinned consumer projects
- Reduction in warnings from usage matching compared with a raw API diff, with any real breaks it misses counted
- Agreement with a hand-labelled set of release pairs, with disagreements listed
- Analysis time per release pair, cold and cached

## Tests
- Hand-written v1.0.0 and v1.1.0 fixture modules with an expected change list worked out by hand: removed function, changed parameter, added interface method, added struct field, renamed type
- Usage matching: a fixture consumer calls one changed and one unchanged symbol, and only the changed one is reported with the correct file and line
- Embedded types, method values, generics and type aliases resolve to the right dependency symbol
- Version ordering and step classification, covering pre-releases, pseudo-versions, retracted versions, v0 and /v2 module paths
- Proxy client against a local httptest server: path case escaping, 404 and 410, 429 with backoff, corrupt zip, cache hit
- Zip extraction rejects path traversal and oversized archives
- HTTP API contract tests for success and error responses, including localhost-only binding and allowed origins
- Extension logic with node:test on saved API responses, including server not running and module not analysed
- A release that does not type-check is reported as unknown, never as compatible

## Demo
One screenshot shows a pkg.go.dev module page with the extension panel open. The panel has a release timeline with each version marked compatible, breaking or unknown, and the removed or changed symbols for the selected release.

A second screenshot shows the terminal running `semver-drift impact <module>@<version>` on a pinned open-source project. It lists the affected file and line numbers, next to the `go build` errors after the real upgrade so the two can be compared.

The README gives the study table and the precision and recall figures, including the cases the tool got wrong.
