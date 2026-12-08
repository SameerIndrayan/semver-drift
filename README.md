# semver-drift

A Go command-line tool, a local HTTP API and a browser extension that measure
incompatible API changes between releases of Go modules.

Status: foundation (v0.1, unreleased). The download, extraction, type-check
and diff path works end to end on real modules, for one pair (`diff`) or
for every release of one module (`history`); the study over the whole
sample, usage matching and the compile-based evaluation are planned in
[docs/ROADMAP.md](docs/ROADMAP.md).

## Problem

Go developers upgrade dependencies trusting that minor and patch releases do
not break their code. When a release does remove or change an exported
symbol, the usual signal is a failed build after the upgrade. A raw API diff
over-warns, because most changed symbols are ones a given project never
calls.

semver-drift is built to answer two questions:

1. How often do minor and patch releases of a fixed, documented sample of Go
   modules make incompatible API changes?
2. For your own `go.mod`, does a proposed upgrade touch a symbol your code
   actually uses? (planned)

## Approach

- Release lists and `go.mod` files come from the Go module proxy; publication
  times and licences come from deps.dev. The sample is the direct
  requirements of `k8s.io/kubernetes v1.31.0` (rule and counts in
  [docs/DATA.md](docs/DATA.md)).
- Each release's source zip is downloaded through the proxy and its `h1:`
  hash is checked against the Go checksum database (sum.golang.org) before
  anything is extracted, the same check the go command makes. A mismatch,
  or a database that cannot be reached, makes the pair `unknown`. The zip is
  then checked entry by entry and extracted into a private cache. The code is type-checked with
  `go/packages` (cgo off, no toolchain switching) and never run.
- The comparison of two loaded APIs is done by
  [`golang.org/x/exp/apidiff`](https://pkg.go.dev/golang.org/x/exp/apidiff).
  This project's own work is around it: fetching and caching, the safety
  checks, turning apidiff's messages into records (removed, signature
  changed, type changed, added), labelling each pair by semver step, the
  "unknown, never compatible" rule for releases that do not type-check, the
  on-disk report store, the HTTP API and the extension.
- Every compatible or breaking report is written to disk as one JSON file
  per pair (`<cache>/reports/<module>/@pairs/<old>..<new>.json`). The CLI,
  the server and later the study read it before analysing, so a restart
  does not repeat work. A damaged file is analysed again and replaced;
  unknown results are not kept, so an outage is retried next time.
- `history <module>` builds one module's full record: the release list
  from the proxy (same filters as the sample), every consecutive pair
  analysed with at most `-jobs` pairs at a time (default 4), and a
  timeline with a count per semver step. Two pairs that share a release
  wait for each other, so each release is downloaded and type-checked
  once.
- Details a data science student can follow: [docs/HOW_IT_WORKS.md](docs/HOW_IT_WORKS.md).

## Architecture

```mermaid
flowchart LR
  subgraph sources[Public data]
    P[proxy.golang.org<br/>version lists, go.mod, zips]
    D[api.deps.dev v3<br/>publish times, licences]
    S[sum.golang.org<br/>signed go.sum records]
  end
  subgraph go[Go: semver-drift]
    PX[proxy<br/>cache, retry, backoff]
    FE[fetch<br/>safe zip extraction]
    SC[sumcheck<br/>checksum database client]
    SU[surface<br/>go/packages + go/types]
    DR[drift<br/>apidiff + classification]
    VE[versions<br/>semver steps, retractions]
    SA[sample<br/>selection rule, history]
    AN[analyze<br/>one release pair]
    HI[history<br/>every pair of a module]
    ST[store<br/>one JSON report per pair]
    SV[server<br/>loopback REST API]
    CLI[cmd/semver-drift<br/>diff, history, serve]
  end
  subgraph js[JavaScript: extension]
    BG[background.js<br/>fetches the API]
    CS[content.js + logic.js<br/>timeline panel on pkg.go.dev]
  end
  P --> PX
  D --> PX
  S --> SC
  PX --> FE --> SU --> DR
  VE --> DR
  PX --> SA --> VE
  AN --> PX & SC & FE & SU & DR
  AN <--> ST
  SV --> ST
  CLI --> AN
  CLI --> HI --> AN
  HI --> SA
  CLI --> SV --> AN
  SA -->|data/sample/releases.json| SV
  BG -->|GET /api/v1/history, /diff| SV
  CS <--> BG
```

| Package | Responsibility |
|---|---|
| `internal/proxy` | Module proxy and deps.dev client: path escaping, on-disk cache, timeouts, minimum gap between requests, retry with backoff on 429/5xx, 404/410 as not found |
| `internal/fetch` | Zip extraction that rejects path traversal, symlinks, case-folding duplicates and oversized archives; records the `h1:` hash |
| `internal/sumcheck` | Checks a zip's `h1:` hash against the checksum database through `golang.org/x/mod/sumdb` (signed tree heads, inclusion proofs, disk cache); reads `GOSUMDB`, `GONOSUMDB`, `GOPRIVATE` |
| `internal/surface` | Loads the importable packages of a release (skips `internal/`, `vendor/`, `main`) |
| `internal/drift` | Runs apidiff, classifies each change, decides compatible / breaking / unknown |
| `internal/versions` | Semver ordering, pre-release and pseudo-version filtering, retractions, step labels |
| `internal/sample` | The selection rule and per-module release history |
| `internal/analyze` | Download, extract, load and diff for one pair; reads the store first and writes the result after; safe to call from several goroutines (one lock per release) |
| `internal/history` | Every consecutive pair of one module with a job limit, in release order, with totals per verdict and per step |
| `internal/report` | Text and JSON output for one pair and for a module timeline |
| `internal/store` | One JSON file per pair, keyed `module@old..new`, case-escaped paths, atomic rename on write, corrupt or stale files rejected |
| `internal/server` | `GET /api/v1/health`, `/history`, `/diff`, `/openapi.yaml`; loopback only, Host and Origin checks |
| `extension/` | Manifest V3 extension, no framework; logic tested with `node:test` |

## Results

All numbers below were produced by code in this repository on 2026-12-08
(UTC), on an Apple M3 Ultra (28 cores), macOS, Go 1.23.4. Raw outputs are in
[docs/results/](docs/results/).

Sample built by `go run ./cmd/fetchdata`: 76 modules, 68 with at least one
tagged release, 2437 releases, 2369 consecutive pairs (704 patch, 581 minor,
1084 v0). The study over all of those pairs has not been run yet.

Analysis time per release pair, `go run ./cmd/bench -real` (cold = empty
semver-drift cache, but the shared Go module cache already held the
dependencies; warm = sources already extracted, median of 5 runs):

| module | pair | step | status | incompatible | cold (ms) | warm median (ms) |
|---|---|---|---|---:|---:|---:|
| github.com/spf13/cobra | v1.7.0..v1.8.0 | minor | compatible | 0 | 908 | 530 |
| github.com/stretchr/testify | v1.8.4..v1.9.0 | minor | compatible | 0 | 987 | 801 |
| github.com/stretchr/testify | v1.9.0..v1.10.0 | minor | breaking | 1 | 1137 | 818 |
| github.com/stretchr/testify | v1.10.0..v1.11.0 | minor | breaking | 1 | 1101 | 830 |
| github.com/stretchr/testify | v1.11.1..v1.12.0 | minor | breaking | 8 | 1047 | 783 |
| gopkg.in/yaml.v3 | v3.0.0..v3.0.1 | patch | compatible | 0 | 552 | 414 |

Median over the 6 pairs: 1017 ms cold, 792 ms warm. With the report store
(2026-12-08, same machine), `semver-drift diff github.com/spf13/cobra v1.7.0
v1.8.0` took 2.52 s the first time (including the checksum database
lookups) and a median of 5.6 ms over 5 later runs, each a new process that
read the stored report and printed the same output. Offline fixture pair
(`go run ./cmd/bench`, also run in CI): 171 ms cold, 45 ms warm, with the 5
incompatible changes worked out by hand in
[testdata/fixtures/shapes/README.md](testdata/fixtures/shapes/README.md).

These six pairs were picked by hand to exercise the pipeline; they say
nothing about how common breaking releases are. Three of the testify minor
releases are flagged as breaking. The 8 changes in v1.11.1..v1.12.0 look
like named function types turned into aliases (screenshot below); most
callers probably still compile, so this may be an over-warning. The planned
compile check exists to measure exactly that.

![semver-drift diff output for testify v1.11.1 to v1.12.0](docs/img/diff-testify.png)

Full record of one module with `history` (2026-12-08, same machine; raw
output in [docs/results/history-cobra.txt](docs/results/history-cobra.txt)
and [history-cobra.json](docs/results/history-cobra.json)):

| module | releases | pairs | compatible | breaking | unknown | semver violations |
|---|---:|---:|---:|---:|---:|---:|
| github.com/spf13/cobra | 27 | 26 | 19 | 7 | 0 | 3 |
| gopkg.in/yaml.v3 | 2 | 1 | 1 | 0 | 0 | 0 |

cobra by step: patch 9 pairs (1 breaking), minor 10 (2 breaking), v0 7 (4
breaking). The three flagged v1 releases, checked against the extracted
sources:

- v1.4.0 (minor) removed the generator packages under the `cobra/`
  directory (`github.com/spf13/cobra/cobra/cmd` and `.../cobra/tpl`).
- v1.9.0 (minor) introduced `type CompletionFunc func(...)`, a new named
  type, and used it in four places where a function type had been written
  out in full; `InitDefaultCompletionCmd()` also gained a variadic
  parameter.
- v1.9.1 (patch) turned it into an alias,
  `type CompletionFunc = func(...)`, and the report is the reverse of the
  four v1.9.0 changes plus `CompletionFunc` itself. Because aliases are
  resolved before comparison (see Limitations), this is reported as a
  break; most callers probably compile against both.

Whether these changes break real callers is what the planned compile check
is for. Analysing all 26 pairs from an empty cache took about 21 s with
`-jobs 1` and about 11 s with `-jobs 4` (two runs each, details in
[docs/results/history-timing.md](docs/results/history-timing.md)).

## How to run

Requirements: Go 1.23 or later, Node 20 or later (only for the extension
tests), network access to proxy.golang.org and sum.golang.org.

```
go build -o bin/semver-drift ./cmd/semver-drift

# compare two releases (exit 0 compatible, 1 breaking, 3 unknown)
./bin/semver-drift diff github.com/stretchr/testify v1.9.0 v1.10.0
./bin/semver-drift diff -json github.com/spf13/cobra v1.7.0 v1.8.0

# every pair of one module, oldest first (exit 1 if any pair is breaking,
# else 3 if any is unknown); progress goes to stderr
./bin/semver-drift history gopkg.in/yaml.v3
./bin/semver-drift history -jobs 8 -json github.com/spf13/cobra > cobra.json

# zips are verified against sum.golang.org by default; -sumdb takes the
# GOSUMDB syntax ("name+key url" for another database, "off" to trust the
# proxy), and GONOSUMDB / GOPRIVATE modules are not looked up
./bin/semver-drift diff -sumdb off github.com/spf13/cobra v1.7.0 v1.8.0

# the test that queries the real sum.golang.org (skipped by default)
SEMVER_DRIFT_NET=1 go test -run Real ./internal/sumcheck

# reports are stored under <cache>/reports; a second run of the same pair
# prints the stored report (and its path on stderr). -store DIR moves the
# store, -store off analyses every time
./bin/semver-drift diff -store off github.com/spf13/cobra v1.7.0 v1.8.0

# local API for the extension (loopback only); it reads the same store
# and so keeps earlier results across restarts
./bin/semver-drift serve
curl 'http://127.0.0.1:7070/api/v1/history?module=github.com/spf13/cobra'

# tests
go test ./...
(cd extension && npm test)

# measurements
go run ./cmd/bench          # offline fixture
go run ./cmd/bench -real    # real modules

# rebuild the committed sample from the proxy and deps.dev
go run ./cmd/fetchdata -out data/sample
```

The extension: open `chrome://extensions`, enable developer mode, "Load
unpacked" and pick `extension/`. With `semver-drift serve` running, module
pages on pkg.go.dev get a panel with the release timeline; click a release
to load its diff.

## Limitations

- Only type-level changes are seen. A function that keeps its signature but
  changes behaviour is reported as compatible.
- apidiff's rules are stricter than "your code still compiles": adding a
  method to an interface breaks only code that implements it, and adding a
  field can break only unkeyed struct literals. Usage matching (planned) is
  meant to narrow this down.
- Type aliases are turned off (`godebug gotypesalias=0` in `go.mod`) because
  this apidiff version panics on them. An alias is therefore compared as the
  type it names, which explains reports like the testify one above.
- A release that does not type-check (missing dependency, needs a newer Go,
  needs cgo, build tags) is reported as `unknown`, not compatible. Only the
  default build context (the host OS and architecture) is checked.
- The sample is the dependency list of one large project, not a random
  sample of Go modules.
- A stored report is reused as long as its file passes the checks (format
  number, pair, step, verdict consistent with its changes). After a change
  to the analysis the format number has to be raised, or the store deleted,
  or old verdicts are kept. A report is also reused under another `-sumdb`
  setting than the one it was made with.
- Unknown results are not stored, so a release that never type-checks is
  analysed again on every run.
- The checksum database is queried directly at `https://<name>`, not
  through the proxy's `/sumdb/` endpoint as the go command can. Modules
  matched by `GONOSUMDB` or `GOPRIVATE` are analysed unverified, as the go
  command does. Two processes sharing one cache directory can overwrite
  each other's latest tree head with an older (still consistent) one.
- `history` analyses every pair the proxy lists, including v0 steps; there
  is no option yet to limit it to recent releases. A module with hundreds
  of releases takes minutes on the first run.
- Timings depend heavily on the shared Go module cache and the network.

## Licence

MIT for this code. Module sources analysed by the tool keep their own
licences and are never committed. deps.dev data: see docs/DATA.md.
