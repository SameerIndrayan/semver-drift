# semver-drift

[![CI](https://github.com/SameerIndrayan/semver-drift/actions/workflows/ci.yml/badge.svg)](https://github.com/SameerIndrayan/semver-drift/actions/workflows/ci.yml)

A Go command-line tool, a local HTTP API and a browser extension that measure
incompatible API changes between releases of Go modules.

Status: v1.0.0. [CHANGELOG.md](CHANGELOG.md) lists what each version
changed and what 1.0.0 promises to keep (the commands, flags, exit codes,
`-json` output and `/api/v1`), and the badge above shows the last GitHub Actions run of
`ci.yml` on main. The download, extraction, type-check and diff path
works end to end on real modules, for one pair (`diff`) or
for every release of one module (`history`) or the whole sample (`study`),
and the verdicts are checked against 40 hand-labelled pairs (`agree`).
`usage` lists every dependency symbol a project references, with file and
line, and `impact` matches that list against the diff of a proposed
upgrade. `cmd/warnings` measures, on 196 real upgrades, how many raw diff
warnings that removes and which compiler errors it misses. `cmd/eval`
applies 93 `go get` upgrades to 17 pinned open-source projects and gives
the precision and recall of `impact` against `go build`. The local API
serves stored histories and `impact` too, and contract tests hold its
responses to `openapi.yaml`. The extension opens in the browser side panel
next to a pkg.go.dev page and shows the module's release timeline and, for
the picked release, the removed and changed symbols per package. Remaining stages
are in [docs/ROADMAP.md](docs/ROADMAP.md).

![pkg.go.dev page for zap v1.15.0 zapcore with the semver-drift side panel open](docs/img/panel-zap.png)

The extension's side panel next to `pkg.go.dev/go.uber.org/zap@v1.15.0/zapcore`,
taken on 2026-12-10 in headless Chrome 158 with the unpacked extension loaded
and `semver-drift serve -cache .cache` running on the study's store. The
panel picked v1.15.0 from the URL: 36 releases, 2 breaking, 15 compatible,
18 not analysed, and for v1.14.1 -> v1.15.0 (minor step) 11 incompatible
changes, ten of them `zapcore.FieldType` constants whose values moved up by
one.

![semver-drift impact on cobra v1.9.1 next to go build after the real upgrade](docs/img/impact-cobra.gif)

`semver-drift impact` on a copy of spf13/cobra v1.9.1 for the pflag
v1.0.6 -> v1.0.8 patch upgrade, then the real `go get` and `go build`,
recorded on 2026-12-10 (Go 1.23.4, linux/amd64 build, cgo off). `impact`
names the same three positions the compiler rejects: `command.go:42:30`,
`command.go:1875:12` and `command.go:1875:40` (pflag removed
`ParseErrorsWhitelist`). It is the cobra case from the warning measurement
below.

Both images are made by `scripts/readme_images.sh` (`make readme-images`)
from real runs; every line of output in the GIF is what the command printed,
only the typing is animated. How: [docs/HOW_IT_WORKS.md](docs/HOW_IT_WORKS.md),
section 15.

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
   actually uses, and does the compiler agree? (`usage`, `impact`, and
   `cmd/eval` for the check against `go build`)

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
- `usage [dir]` type-checks your own module with `go/packages` and walks
  every identifier the type checker resolved. Each one that names a symbol
  of another (non standard library) module becomes one row: file, line,
  column, module and version, defining package and symbol. A promoted
  method like `s.Hello()` (where `Server` embeds `Base`) is reported as
  `Base.Hello` plus the embedded field `Server.Base` it goes through; a
  method of `Box[string]` as `Box.Get` with the type argument kept; an alias
  `kit.Handle = Server` as `Server`, with the alias name kept, because
  removing the alias breaks the line too. Method values and method
  expressions are marked.
- `impact <module>@<version> [dir]` reads the version of the module your
  `go.mod` requires, diffs it against the proposed one (the same path as
  `diff`, so the store and checksum checks apply), runs `usage`, and keeps
  only the incompatible changes that touch a listed symbol. A reference
  is hit when it names the changed symbol, when it uses a member `T.X` of
  a removed or changed type `T`, when its whole package was removed, or
  when it names an interface that gained a method. Exit 1 if anything is
  hit, so it can gate an upgrade in CI.
- `cmd/warnings` measures that narrowing on real upgrades: the sample
  modules at real releases, each dependency bump their next release made,
  `go build` before and after, compiler error lines against `impact`'s
  lines. It reports raw vs matched warnings and the breaks matching
  misses (Results below).
- `cmd/eval` checks `impact` against the compiler on 17 pinned
  open-source projects (helm, caddy, controller-runtime, ...): each
  upgrade is applied with `go get` in a temp copy, built with `go build`,
  and scored as precision and recall per line and per upgrade, with every
  wrong case listed (Results below).
- Details a data science student can follow: [docs/HOW_IT_WORKS.md](docs/HOW_IT_WORKS.md).
- One upgrade worked through by hand, from the diff to the precision and
  recall interval, with every number checkable on paper:
  [docs/WORKED_EXAMPLE.md](docs/WORKED_EXAMPLE.md).

## Architecture

```mermaid
flowchart LR
  subgraph sources[Public data]
    P[proxy.golang.org<br/>version lists, go.mod, zips]
    D[api.deps.dev v3<br/>publish times, licences]
    S[sum.golang.org<br/>signed go.sum records]
    I[index.golang.org<br/>feed of new versions]
  end
  subgraph core[Go: one release pair]
    PX[proxy<br/>cache, retry, backoff]
    FE[fetch<br/>safe zip extraction]
    SC[sumcheck<br/>checksum database client]
    SU[surface<br/>go/packages + go/types]
    DR[drift<br/>apidiff + classification]
    VE[versions<br/>semver steps, retractions]
    AN[analyze<br/>one release pair]
    ST[store<br/>one JSON report per pair]
  end
  subgraph proj[Go: your project]
    UG[usage<br/>symbols your module uses]
    IM[impact<br/>used symbols that break]
  end
  subgraph meas[Go: measurements]
    SA[sample<br/>selection rule, history]
    HI[history<br/>every pair of a module]
    STU[study<br/>verdicts over the sample, Wilson]
    AG[agree<br/>hand labels, kappa]
    WA[warnings<br/>raw vs matched, go build]
    EV[eval<br/>go get on pinned projects,<br/>precision and recall]
    BE[bench<br/>seeded pair draw, median and p90]
    WT[watch<br/>index feed, new pairs of the sample]
  end
  subgraph out[Go: output and serving]
    RE[report<br/>text and JSON]
    SV[server<br/>loopback REST API]
    CLI[cmd/semver-drift<br/>diff, history, usage, impact, serve, watch]
    CMD[cmd/study, cmd/agree,<br/>cmd/warnings, cmd/eval, cmd/bench]
  end
  subgraph tests[Go: offline tests]
    TP[testproxy<br/>fixture dirs as a module proxy]
  end
  subgraph js[JavaScript: extension]
    BG[background.js<br/>toolbar button opens the panel]
    SP[sidepanel.js + logic.js<br/>side panel: timeline, symbols per package]
  end
  P --> PX
  D --> PX
  S --> SC
  PX --> FE --> SU --> DR
  VE --> DR
  PX --> SA --> VE
  AN --> PX & SC & FE & SU & DR
  AN <--> ST
  IM --> UG & DR
  HI --> AN
  HI --> SA
  STU --> HI
  AG -->|data/labels.csv| STU
  WA --> IM
  EV --> IM & WA & STU
  CLI --> AN & HI & UG & IM & SV & RE
  CMD --> STU & AG & WA & EV & RE
  CMD --> ST
  CMD --> BE
  BE -->|data/sample/releases.json| SA
  I --> PX
  WT --> PX & VE
  WT -->|data/sample/releases.json| SA
  CLI --> WT
  SV --> AN & HI & IM & ST
  SA -->|data/sample/releases.json| SV
  TP -.->|stands in for P in tests and cmd/bench| PX
  SP -->|GET /api/v1/history, /diff| SV
  BG --> SP
```

| Package | Responsibility |
|---|---|
| `internal/proxy` | Module proxy and deps.dev client: path escaping, on-disk cache, timeouts, minimum gap between requests, retry with backoff on 429/5xx, 404/410 as not found |
| `internal/fetch` | Zip extraction that rejects path traversal, symlinks, case-folding duplicates and oversized archives; records the `h1:` hash |
| `internal/sumcheck` | Checks a zip's `h1:` hash against the checksum database through `golang.org/x/mod/sumdb` (signed tree heads, inclusion proofs, disk cache); reads `GOSUMDB`, `GONOSUMDB`, `GOPRIVATE` |
| `internal/surface` | Loads the importable packages of a release (skips `internal/`, `vendor/`, `main`) |
| `internal/usage` | Every dependency symbol a module references, with file:line:col; promoted fields and methods, method values, generic instances and aliases resolved to the defining symbol |
| `internal/impact` | Intersects usage with the incompatible changes of an upgrade (same symbol, member of a changed type, removed package, interface that gained a method); required version and replace from `go.mod` |
| `internal/eval` | Pinned consumers, upgrade targets, scoring `impact` lines against compiler errors on the same statement, precision and recall with Wilson intervals |
| `internal/warnings` | Real upgrades from consecutive consumer `go.mod` files, `go build` error parsing, scoring `impact` lines against compiler lines, the raw vs matched tally |
| `internal/drift` | Runs apidiff, classifies each change, decides compatible / breaking / unknown |
| `internal/versions` | Semver ordering, pre-release and pseudo-version filtering, retractions, step labels |
| `internal/sample` | The selection rule and per-module release history |
| `internal/analyze` | Download, extract, load and diff for one pair; reads the store first and writes the result after; safe to call from several goroutines (one lock per release) |
| `internal/history` | Every consecutive pair of one module with a job limit, in release order, with totals per verdict and per step |
| `internal/report` | Text and JSON output for one pair and for a module timeline |
| `internal/study` | Every pair of every sample module with a job limit, verdict counts per step (v1+ patch, v1+ minor, v0), breaking share with Wilson interval and the bounds if unknowns went either way, unknown reasons |
| `internal/bench` | Seeded draw of release pairs from `data/sample` for `cmd/bench`, median and nearest-rank p90 of the fetch, load, diff and total times, cold and cached |
| `internal/watch` | Pages the index.golang.org feed from a timestamp (inclusive `since`, ties at a page edge skipped, a full page on one timestamp reported), keeps sampled paths and lists the release pairs the sample did not have, plus sample pairs a back port split |
| `internal/agree` | Seeded draw of pairs to label, labels CSV, 2x2 table, agreement with Wilson interval, Cohen's kappa, disagreement list |
| `internal/testproxy` | Serves fixture directories as a module proxy (and a checksum database) on `httptest`, so the download, extract, load and diff path runs offline in tests and in `cmd/bench` |
| `internal/store` | One JSON file per pair, keyed `module@old..new`, case-escaped paths, atomic rename on write, corrupt or stale files rejected |
| `internal/server` | `GET /api/v1/health`, `/history`, `/history/stored`, `/diff`, `/impact`, `/openapi.yaml`; loopback only, Host and Origin checks, impact only inside `-projects` dirs; contract tests validate every response against `openapi.yaml` |
| `extension/` | Manifest V3 side panel, no framework: follows the active pkg.go.dev tab, picks a release, groups its removed and changed symbols by package; logic tested with `node:test` on saved API responses |
| `scripts/readme_images.sh`, `scripts/capture/` | The two images at the top: loads the unpacked extension into headless Chrome over the DevTools protocol, opens the real side panel, and records `impact` and `go build` on cobra into a GIF; frame planning tested with `node:test` |

## Results

All numbers below were produced by code in this repository on 2026-12-08
(UTC), on an Apple M3 Ultra (28 cores), macOS, Go 1.23.4. Raw outputs are in
[docs/results/](docs/results/).

Sample built by `go run ./cmd/fetchdata`: 76 modules, 68 with at least one
tagged release, 2437 releases, 2369 consecutive pairs (704 patch, 581 minor,
1084 v0). The verdicts of the study over those pairs are in
[data/results/study.md](data/results/study.md) and `study.json`.

### Breaking releases in the sample

`make study` (`cmd/study`) over every pair of the sample, committed on
2026-12-09 (same machine, Go 1.23.4). The table is the top of
[data/results/study.md](data/results/study.md); a test renders it again
from `study.json` and checks the rows below match. Breaking share is
breaking / (compatible + breaking), with a Wilson 95% interval; the next
column is the share if every unknown pair had been compatible, or breaking.

| pairs | modules | pairs analysed | compatible | breaking | unknown | breaking share (95% CI) | if unknowns were compatible / breaking | modules with a breaking pair |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| v1+ patch | 37 | 704 | 240 | 179 | 285 | 42.7% (38.1%-47.5%) | 25.4% / 65.9% | 18 |
| v1+ minor | 37 | 581 | 94 | 182 | 305 | 65.9% (60.2%-71.3%) | 31.3% / 83.8% | 17 |
| v1+ patch and minor | 41 | 1285 | 334 | 361 | 590 | 51.9% (48.2%-55.6%) | 28.1% / 74.0% | 21 |
| v0 (no promise) | 34 | 1084 | 457 | 155 | 472 | 25.3% (22.0%-28.9%) | 14.3% / 57.8% | 23 |

Unknown pairs: 1062 (needs newer go 519, type-check 269, other platform
140, dependencies 103, no packages 15, download 10, checksum 4, other 2).
Breaking here is apidiff's rule (some code could stop compiling), which
the hand labels below show is much wider than "callers break". Three
modules hold most of the v1+ breaking pairs: grpc 133, ginkgo/v2 72 and
gomega 70 of 361. None of the 2369 pairs ended in an apidiff crash (no
`apidiff failed` error in `study.json`), so the alias workaround in
Limitations held over the whole sample.

Analysis time per release pair on 30 pairs drawn by seed from the whole
sample (2026-12-10, same machine, Go 1.23.4, macOS 26.5.1):

    go run ./cmd/bench -sample data/sample/releases.json -pairs 30 -seed issue-15 -n 3

Cold is the first analysis with an empty semver-drift cache for that pair
(download from proxy.golang.org, extract, type-check, diff; no checksum
database lookup). Cached is the median of 3 later analyses with the zips
and extracted sources already on disk, so it is mostly type-checking
again. The Go module cache, where the dependencies of the analysed release
come from, is shared between runs. The draw has 14 v0, 10 patch and 6
minor pairs (the sample has 1084, 704 and 581) and 8 breaking, 9
compatible and 13 unknown verdicts, all 30 the same as in the study.
Per-pair rows of both runs are in
[docs/results/bench-sample.md](docs/results/bench-sample.md). Times in ms:

| stage | run | cold median | cold p90 | cached median | cached p90 |
|---|---|---:|---:|---:|---:|
| fetch | 1 | 343 | 1018 | 8.3 | 65 |
| load | 1 | 2930 | 9779 | 745 | 1047 |
| diff | 1 | 0.10 | 6.8 | 0.10 | 7.5 |
| total | 1 | 3420 | 10798 | 765 | 1078 |
| fetch | 2 | 377 | 1007 | 9.0 | 66 |
| load | 2 | 833 | 1141 | 741 | 1057 |
| diff | 2 | 0.14 | 7.8 | 0.11 | 7.6 |
| total | 2 | 1220 | 2156 | 765 | 1088 |

Run 1 was the first time these pairs ran on this machine; run 2 is the
same command right after. Only cold load changed much (median 2930 to 833
ms, p90 9779 to 1141): in run 1, loading a release also filled the Go
module cache with dependencies it did not have yet (cadvisor v0.19.4 to
v0.19.5 took 17.4 s to load cold in run 1 and 0.6 s cached). So for a
pair nobody on the machine has built against, expect seconds; once the
dependencies are local, about 1.2 s cold and 0.8 s cached, almost all of
it type-checking. The diff itself is under 0.2 ms at the median and under
12 ms for every pair, so apidiff is never the bottleneck. Unknown pairs
are cheap when they fail early (prometheus/common v0.68.0 to v0.68.1 needs
a newer Go and stops after 44 ms of loading) and as slow as the rest when
type-checking is what fails.

The earlier hand-picked pairs, `go run ./cmd/bench -real` on 2026-12-08
(older bench, total time only; cold = empty semver-drift cache, warm =
median of 5 runs):

| module | pair | step | status | incompatible | cold (ms) | warm median (ms) |
|---|---|---|---|---:|---:|---:|
| github.com/spf13/cobra | v1.7.0..v1.8.0 | minor | compatible | 0 | 908 | 530 |
| github.com/stretchr/testify | v1.8.4..v1.9.0 | minor | compatible | 0 | 987 | 801 |
| github.com/stretchr/testify | v1.9.0..v1.10.0 | minor | breaking | 1 | 1137 | 818 |
| github.com/stretchr/testify | v1.10.0..v1.11.0 | minor | breaking | 1 | 1101 | 830 |
| github.com/stretchr/testify | v1.11.1..v1.12.0 | minor | breaking | 8 | 1047 | 783 |
| gopkg.in/yaml.v3 | v3.0.0..v3.0.1 | patch | compatible | 0 | 552 | 414 |

Median over those 6 pairs: 1017 ms cold, 792 ms warm, in the same range as run 2
above. With the report store
(2026-12-08, same machine), `semver-drift diff github.com/spf13/cobra v1.7.0
v1.8.0` took 2.52 s the first time (including the checksum database
lookups) and a median of 5.6 ms over 5 later runs, each a new process that
read the stored report and printed the same output. Offline fixture pair
(`go run ./cmd/bench`, also run in CI, 2026-12-10): 136 ms cold and 47 ms
cached in total, with the 5 incompatible changes worked out by hand in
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

### Agreement with hand labels

40 v1+ patch and minor pairs from the study were labelled by hand
(`data/labels.csv`, one note per pair): `breaking` if code that ordinary
callers write against the old release stops compiling against the new
one, else `compatible`. The pairs were drawn by `go run ./cmd/agree -draw`
(seed `issue-6`): 20 the tool called breaking and 20 it called compatible,
at most 2 per verdict from one module. Rule and method:
[docs/HOW_IT_WORKS.md](docs/HOW_IT_WORKS.md), section 10. The output below
is `go run ./cmd/agree` (2026-12-09), copied from
[data/results/agreement.md](data/results/agreement.md):

Labelled pairs: 40; compared: 40.

| tool says | label breaking | label compatible | total |
|---|---:|---:|---:|
| breaking | 8 | 12 | 20 |
| compatible | 0 | 20 | 20 |
| total | 8 | 32 | 40 |

- Agreement: 28 of 40, 70.0% (95% CI 54.6%-81.9%).
- Cohen's kappa: 0.40.
- Pairs the tool calls breaking that break callers by hand label: 8 of 20, 40.0% (95% CI 21.9%-61.3%).
- Pairs the tool calls compatible that are compatible by hand label: 20 of 20, 100.0% (95% CI 83.9%-100.0%).

Disagreements (12):

| module | pair | step | tool | label | note |
|---|---|---|---|---|---|
| github.com/golang/protobuf | v1.4.1..v1.4.2 | patch | breaking (1) | compatible | proto.Message is the same alias (= protoiface.MessageV1) in both releases. The reported 'changed from type to func' is a tool artefact: with aliases resolved, apidiff matches the type to the function proto.MessageV1. |
| github.com/golang/protobuf | v1.5.1..v1.5.2 | patch | breaking (1) | compatible | jsonpb fix for null values with custom unmarshalers; nothing exported changed. Same false proto.Message 'type to func' report as every golang/protobuf v1.4+ pair. |
| github.com/onsi/ginkgo/v2 | v2.9.7..v2.10.0 | minor | breaking (3) | compatible | Only the version constants changed value (CHANGELOG: new --tags flag for ginkgo generate). Code using GINKGO_VERSION still compiles. |
| github.com/onsi/ginkgo/v2 | v2.23.3..v2.23.4 | patch | breaking (3) | compatible | Version constants changed value; the rest is internal fixes. Nothing a caller references was removed or retyped. |
| github.com/onsi/gomega | v1.4.3..v1.5.0 | minor | breaking (1) | compatible | GOMEGA_VERSION value changed. GomegaAssertion, GomegaAsyncAssertion and GomegaWithT became aliases of new Assertion, AsyncAssertion and WithT (CHANGELOG: remove stuttering), so old names keep working. |
| github.com/onsi/gomega | v1.10.1..v1.10.2 | patch | breaking (1) | compatible | GOMEGA_VERSION value changed; WithT methods reordered and WithT.ExpectWithOffset etc. added. No removal. |
| github.com/robfig/cron/v3 | v3.0.0..v3.0.1 | patch | breaking (1) | compatible | WithParser now takes the ScheduleParser interface instead of the Parser struct; Parser has a value Parse method, so WithParser(cron.NewParser(...)) still compiles. Only storing WithParser in a func(Parser) Option variable would break. |
| github.com/spf13/cobra | v1.8.1..v1.9.0 | minor | breaking (5) | compatible | Introduces named type CompletionFunc for the completion function signature. Function literals and unnamed func values are still assignable, and InitDefaultCompletionCmd(...string) accepts the old zero-argument call. |
| github.com/spf13/cobra | v1.9.0..v1.9.1 | patch | breaking (5) | compatible | CompletionFunc becomes an alias of the same func type; every use still compiles. Reported only because the tool resolves aliases before comparing. |
| google.golang.org/protobuf | v1.21.0..v1.22.0 | minor | breaking (6) | compatible | Methods added to protoreflect descriptor interfaces, which embed an unexported doNotImplement method so no outside type can implement them. protoimpl.WeakFields changed but protoimpl is documented as for generated code only; other changes are constant values. |
| google.golang.org/protobuf | v1.23.0..v1.24.0 | minor | breaking (1) | compatible | Only protoimpl.MaxVersion changed value (23 to 24); additions otherwise. |
| gopkg.in/square/go-jose.v2 | v2.0.0..v2.0.1 | patch | breaking (1) | compatible | Encrypter interface gains Options(); Encrypter values come from NewEncrypter and the package does not expect callers to implement it. Callers using an Encrypter still compile. |

Every compatible verdict held up; 12 of the 20 breaking verdicts did not.
The causes: a version constant changing value (ginkgo, gomega, protobuf's
`protoimpl.MaxVersion`, 5 pairs), an alias or a new named function type
that existing code still compiles against (cobra twice, robfig/cron), a
method added to an interface callers do not implement (protobuf
descriptors, go-jose `Encrypter`), and a tool error on golang/protobuf's
`proto.Message` alias (2 pairs). Because the sample has 20 pairs of each
verdict, the 70% agreement is for this balanced set, not for all study
pairs; the per-verdict rates are the ones to carry over. One person
labelled, with the tool's change list in view.

### Usage on this repository

`semver-drift usage .` run on this repository itself on 2026-12-09
(Go 1.23.4, macOS, same machine as above):

| Module | References | Distinct symbols |
|---|---|---|
| golang.org/x/mod v0.22.0 | 67 | 36 |
| golang.org/x/tools v0.28.0 | 57 | 30 |
| golang.org/x/exp (apidiff) | 11 | 8 |
| total | 135 | 74 |

By kind: 52 fields, 49 functions, 12 constants, 11 types, 6 methods, 5
variables. With `-tests` the total is 140 references to the same 74
symbols. Two lines use a promoted field: `r.Low` and `r.High` in
`internal/versions/versions.go:149` read `modfile.VersionInterval.Low` and
`.High` through the embedded field `modfile.Retract.VersionInterval`, and
both are listed (checked by hand against the x/mod source). Of apidiff's
API the project uses 8 symbols, so a diff of a new x/exp release could
only break this project through those 8. A run takes 0.47 s with a warm
build cache (0.93 s on the first run).

The correctness check is the fixture pair in
[testdata/fixtures/usage](testdata/fixtures/usage/README.md): 21
references, each line and column worked out by hand, covering embedded
types, promoted methods and fields, a method value, a method expression,
generic types and functions with inferred type arguments, and three kinds
of alias. The tests pass with alias nodes off (this module's setting) and
on (`GODEBUG=gotypesalias=1`).

### Impact on this repository

`semver-drift impact` run on this repository on 2026-12-09 against the
real proxy and checksum database (same machine; wall time includes the
download on the first run):

| Upgrade | Step | Incompatible changes in the diff | Places hit here | Time |
|---|---|---|---|---|
| golang.org/x/mod v0.22.0 -> v0.24.0 | v0 | 0 | 0 | 5.3 s |
| golang.org/x/tools v0.28.0 -> v0.30.0 | v0 | 1 (`checker.Options`) | 0 | 19.3 s |
| golang.org/x/tools v0.28.0 -> v0.36.0 | v0 | 3 (`checker.Options`, packages `go/expect` and `go/packages/packagestest` removed) | 0 | 12.1 s |

So a raw diff would warn three times for the x/tools v0.36.0 upgrade and
`impact` warns zero times, because this project uses none of those
symbols (57 references to x/tools, all in `go/packages`). This has not
yet been checked by actually upgrading and building; that is the
evaluation stage. Type-level matching also cannot see that a newer x/tools
may need a newer Go version.

The correctness check is the fixture in
[testdata/fixtures/impact](testdata/fixtures/impact/README.md): an app
that calls a changed `Parse` and an unchanged `Format`, uses a removed
method as a method value, calls a removed method promoted through an
embedded field, and assigns its own type to an interface that gains a
method. `impact` reports exactly main.go lines 15, 20, 23 and 24, and not
`Format` (line 19) or the unchanged `Source.Read` (line 25). Moving the
fixture to v1.1.0 and running `go build` fails at the same four lines.

```
example.com/meter v1.0.0 -> v1.1.0 (minor step) in example.com/app
note: go.mod replaces example.com/meter with ../meter/v1.0.0, the diff compares the proxy releases
main.go:15:18  meter.Parse          signature-changed  changed from func(string) (Reading, error) to func(string, bool) (Reading, error)
main.go:20:14  meter.Reading.Scale  removed            method value
main.go:23:16  meter.Base.Label     removed            promoted via Base
main.go:24:16  meter.Source.Close   added              breaks only if your types implement Source
4 places in your code hit 4 of 5 incompatible changes (12 references to the module)
not used here: meter.Max
BREAKS: the upgrade changes symbols you use
```

### The local API on real data

The contract is [internal/server/openapi.yaml](internal/server/openapi.yaml),
also served at `/api/v1/openapi.yaml`. Every object in it is closed
(`additionalProperties: false`) and lists its required fields.
`internal/server/contract_test.go` sends requests for every documented
path and status (200, 400, 403, 404, 422, 503) to the real handlers and
validates status, content type and body against the file. It fails when a
handler adds, drops or renames a field, sends `null` for an array or map,
uses an error code or status the file does not list, or when a route and a
path in the file stop matching. The saved responses the extension's
`node:test` suite uses are validated against the same schemas. Breaking
each of these on purpose (renaming `from_store`, adding a health field,
removing the null guard, answering 500 instead of 422, renaming
`store_off`) made the test fail with the field path in the message.

Run on 2026-12-10 against the store the study left in `.cache/reports`
(1322 stored pairs) with `serve -cache .cache -projects .`:

- `/api/v1/history/stored?module=github.com/spf13/cobra` returned 26
  stored pairs over 27 releases: 19 compatible, 7 breaking, 3 of them v1+
  patch or minor breaks (v1.3.0 -> v1.4.0, v1.8.1 -> v1.9.0,
  v1.9.0 -> v1.9.1). Nothing was analysed for it.
- `/api/v1/impact` on this repository for golang.org/x/tools v0.36.0
  returned 3 incompatible changes, 57 references, 0 hits and
  `affected: false`. Apart from `affected`, the body was identical to
  `semver-drift impact -json golang.org/x/tools@v0.36.0 .`.
- The same request with `dir=/tmp` got 403 `project_not_allowed`, and a
  request with `Origin: https://evil.example` got 403 `origin_not_allowed`.

### The side panel on real data

The panel page was loaded in headless Chrome on 2026-12-10 against
`serve -cache .cache` (the same store), with the tab URL stubbed (the
screenshot at the top is the real side panel, loaded with the extension):

- `pkg.go.dev/go.uber.org/zap@v1.15.0/zapcore` picked v1.15.0 from the URL
  and showed "36 releases: 2 breaking, 15 compatible, 0 unknown, 18 not
  analysed; 2 break a semver promise." For v1.14.1 -> v1.15.0 (minor) it
  listed 11 changed symbols, all incompatible, and 9 added: in the root
  package `SamplingConfig` (no longer comparable), in `zapcore` ten
  `FieldType` constants whose values moved up by one (`ErrorType` 25 to
  26 and so on), because a new constant was inserted before them.
- `pkg.go.dev/github.com/opencontainers/runc` is in the sample but none of
  its 58 release pairs was analysed; the panel draws the 59 releases and
  says which `history` command fills them in.
- `pkg.go.dev/example.com/none` said the module is not in the sample.
- With no server running, every page said how to start it.

These responses are saved under `extension/test/fixtures/` and the
`node:test` suite checks the grouping and the selection on them; the Go
contract test validates the same files against `openapi.yaml`.

### Warning reduction on real upgrades

Produced on 2026-12-10 (same machine, Go 1.23.4) by

```
GOMODCACHE=$PWD/.cache/gomod GOCACHE=$PWD/.cache/gobuild \
  go run ./cmd/warnings -cache .cache -jobs 8 -fresh
```

(`make warnings` is the same without `-fresh`; the run took 2 min 46 s
with a warm module cache). Full output, every case and every error line:
[data/results/warnings.md](data/results/warnings.md) and `warnings.json`.

The consumers are the sample modules pinned at real releases, and the
upgrades are the ones their maintainers made: every direct requirement
that release `vN+1` raised over `vN`, applied alone to the code of `vN`,
for the 2 newest such release steps per consumer. Each case is built with
`go build` before and after the upgrade (linux/amd64, cgo off), and the
compiler's error lines are compared with the lines `impact` reports.
Method: [docs/HOW_IT_WORKS.md](docs/HOW_IT_WORKS.md), section 11.

196 upgrades from 80 release steps of 42 consumers; 130 measured in 35
consumers (60 did not build before the upgrade, mostly `replace`
directives pointing at sibling modules that are not in the module zip; 6
diffs could not be made).

| warnings over 130 measured upgrades | raw diff | usage matched |
|---|---:|---:|
| incompatible changes reported | 801 | 14 |
| upgrades with at least one warning | 53 | 9 |

Usage matching removes 98.3% of the reported changes (1 - 14/801) and
44 of the 53 warned upgrades.

| real breaks (go build after the upgrade) | count |
|---|---:|
| upgrades whose build failed | 4 |
| failed in the consumer's own code | 2 |
| of those, warned by usage matching | 2 |
| failed only inside another dependency | 2 |
| of those, warned by usage matching | 0 |
| error lines in the consumers' own code | 3 |
| of those, on a line `impact` reported | 3 |
| upgrades warned by usage matching that still compiled | 7 |

Missed breaks: 0 in the consumers' own code, 2 upgrades that broke inside
another module. Checked by hand:

- spf13/cobra v1.9.1 with spf13/pflag v1.0.6 -> v1.0.8: pflag removed
  `ParseErrorsWhitelist`; `impact` reported `command.go:42` and
  `command.go:1875`, exactly the two lines the compiler rejected.
- golang/protobuf v1.5.3 with google.golang.org/protobuf v1.26.0 ->
  v1.33.0: the removed `descriptorpb.Default_FileOptions_PhpGenericServices`
  breaks `protoc-gen-go/descriptor/descriptor.pb.go:106`, reported. The
  second reported line (`proto/wire.go:67`, `UnmarshalState` whose
  argument struct changed) still compiles.
- Missed: container-storage-interface/spec v1.9.0 with the same
  protobuf upgrade fails inside its dependency golang/protobuf v1.5.3
  (the line above), not in its own code. Missed: Microsoft/hcsshim
  v0.14.1 with opencontainers/runtime-spec v1.2.1 -> v1.3.0 fails in
  containerd/cgroups/v3 v3.0.5 (`Pids.Limit` became `*int64`). The real
  releases avoided both: hcsshim v0.15.0 raised cgroups/v3 to v3.1.3 in
  the same release, csi spec v1.10.0 no longer requires golang/protobuf
  directly (`// indirect` in its go.mod), and golang/protobuf v1.5.4 itself
  moved to protobuf v1.33.0. One bump at a time does not do that, and
  matching only the consumer's own references cannot see these.
- The 7 warned upgrades that compiled are the over-warnings known from
  the hand labels: protobuf's `protoimpl.MaxVersion` constant changing
  value (named by every generated `.pb.go` file, 5 upgrades), and a
  method added to an interface the consumer only calls
  (`protoreflect.EnumDescriptor.IsClosed`, dbus `BusObject.StoreProperty`,
  opencontainers/cgroups `Manager.AddPid`). Over all measured cases
  `impact` reported 44 lines, 3 of which really broke.

Only 4 real breaks occurred, so the missed count is a small sample and
says little about a rate. The x/sys and grpc rows show where most of the
raw diff noise comes from: 235 incompatible changes for one x/net
upgrade in prometheus/common, 133 for one grpc upgrade in etcd's api
module, none used.

### Precision and recall against the compiler

Produced on 2026-12-10 (same machine, Go 1.23.4) by

```
GOMODCACHE=$PWD/.cache/gomod GOCACHE=$PWD/.cache/gobuild \
  go run ./cmd/eval -cache .cache -jobs 8 -fresh
```

(`make eval` is the same without `-fresh`; 1 min 37 s with a warm module
cache, about 9 min on the first run). Full output with every case:
[data/results/eval.md](data/results/eval.md) and `eval.json`. Method:
[docs/HOW_IT_WORKS.md](docs/HOW_IT_WORKS.md), section 12.

The consumers are 17 open-source Go projects, each pinned at its newest
release published before 2024-07-01 ([data/eval/consumers.json](data/eval/consumers.json)):
caddy, delve, task, go-containerregistry, ko, grpc-gateway, yq,
alertmanager, node_exporter, viper, stern, bbolt, helm, kube-state-metrics,
controller-runtime, kind and metrics-server. An upgrade is every direct
requirement that is a sample module with a newer release, moved with
`go get` to the newest release the local Go can apply (6 tried, newest
first). Each project is copied into a temp dir, built with `go build ./...`
(linux/amd64, cgo off, no tests, no `go generate`), the upgrade applied,
and built again. The prediction is `impact` on every module the upgrade
moved that the project's code references, because `go get` moves
dependencies together.

93 upgrades, 88 measured (5 had a diff that could not be made: 4
OpenTelemetry releases and one go-systemd release do not type-check on
their own). 5 upgrades broke the build, all in the projects' own code.

| per upgrade | build fails | builds |
|---|---:|---:|
| `impact` warns | 5 | 6 |
| `impact` silent | 0 | 77 |
| raw diff warns | 5 | 38 |
| raw diff silent | 0 | 45 |

- `impact`: precision 5 of 11, 45.5% (95% CI 21.3%-72.0%); recall 5 of 5,
  100% (95% CI 56.6%-100%).
- Raw diff (any incompatible change in a moved module the project uses):
  precision 5 of 43, 11.6% (95% CI 5.1%-24.5%); recall 5 of 5.

Per line, over the builds that reached type checking: `impact` reported 80
lines, 1 of them broke, and the compiler rejected 1 line of the projects'
own code, which was reported. Precision 1 of 80, 1.2% (95% CI 0.2%-6.7%),
recall 1 of 1 (95% CI 20.7%-100%). 4 more upgrades stopped at an import
the compiler could not resolve, before any type checking, so their 118
reported lines were never compiled and are left out of the line counts.

The 5 breaks, checked by hand:

- caddy v2.8.4, cel-go v0.20.1 -> v0.31.0: `interpreter.NewCall` now takes
  `[]InterpretableV2`. `impact` reported `celmatcher.go:481` (the
  `NewCall(` line); the compiler rejected the argument on line 483 of the
  same call. Counted as hit by the same-statement rule; an exact line
  match would have scored it as one false positive and one miss.
- alertmanager v0.27.0 and node_exporter v1.8.1, each with client_golang
  v1.23.2 and with prometheus/common v0.66.1 (4 upgrades; the client_golang
  one pulls prometheus/common up too): common removed the packages
  `promlog` and `promlog/flag`. `impact` warned for all four with
  "package removed", on the lines that use `promlog`. The compiler stops
  at the import lines (`cmd/alertmanager/main.go:38-39`,
  `node_exporter.go:26-27`), which `impact` does not report because an
  import is not a symbol reference. common v0.66.1 has a `promslog`
  package in its place.

Every wrong upgrade (warned, still builds), checked by hand against the
diff and the source:

| project | upgrade | lines | why it still compiles |
|---|---|---:|---|
| caddy v2.8.4 | client_golang v1.19.1 -> v1.23.2 | 3 | `promhttp.HandlerOpts` stopped being comparable; caddy only builds the struct |
| grpc-gateway v2.20.0 | grpc v1.64.0 -> v1.75.1 | 31 | the move pulls protobuf up: `protoimpl.MaxVersion` changed value (34 to 36), named by 29 generated `.pb.go` files; `HealthClient` gained `List`, grpc-gateway only calls a client |
| grpc-gateway v2.20.0 | protobuf v1.34.1 -> v1.36.12 | 29 | the same `MaxVersion` value change |
| kube-state-metrics v2.12.0 | client_golang v1.19.0 -> v1.23.2 | 1 | `HandlerOpts` comparability |
| kube-state-metrics v2.12.0 | prometheus/common v0.51.1 -> v0.66.1 | 1 | the move pulls client_golang up, same `HandlerOpts` line |
| controller-runtime v0.18.4 | client_golang v1.16.0 -> v1.23.2 | 2 | `HandlerOpts` comparability |

No upgrade broke while `impact` was silent. The 79 false positive lines:
58 `MaxVersion` (29 lines in 2 upgrades), 7 `HandlerOpts`, 12 in caddy's
cel-go upgrade (6 calls to `NewGlobalMacro`/`NewGlobalVarArgMacro`, which
gained a variadic parameter that old calls still satisfy; 5 lines naming
`cel.Program` or `parser.ExprHelper`, interfaces that gained methods caddy
never implements; 1 `call.Args()` whose element type changed but which
caddy only type-asserts) and 2 `HealthClient`. The line list is in
[data/results/eval.md](data/results/eval.md). These are the same
over-warning kinds the hand labels found (constant values, interface
methods callers do not implement), plus "lost comparability" and "gained
a variadic parameter", which break only rare uses.

What this says: with 5 real breaks the recall interval is wide (56.6% to
100%), so "no misses" is weak evidence. Per upgrade, `impact` cut the raw
diff's 38 false alarms to 6. Without two of apidiff's rules (a constant
changing value, a struct losing comparability) 5 of those 6 would be
silent and the 5 breaks would still be warned. Per line it is
noisy, because one changed constant named in every generated file turns
into dozens of lines.

### New releases from the module index

`semver-drift watch -since 2026-12-08` read index.golang.org on
2026-12-10 at 17:24 UTC: 128 pages, 253,993 versions of any module, in
5 min 7 s. Twelve of them were new tagged releases of the 76 sampled
modules, which make 13 pairs the committed sample does not have:

| Module | Pair | Step |
|---|---|---|
| github.com/google/gnostic-models | v0.7.2..v0.7.3 | v0 |
| github.com/onsi/ginkgo/v2 | v2.35.0..v2.36.0 | minor |
| github.com/onsi/gomega | v1.44.0..v1.45.0 | minor |
| go.opentelemetry.io/proto/otlp | v1.11.1..v1.12.0 | minor |
| golang.org/x/crypto | v0.60.0..v0.61.0 | v0 |
| golang.org/x/net | v0.63.0..v0.64.0, v0.64.0..v0.65.0 | v0 |
| golang.org/x/sys | v0.50.0..v0.51.0 | v0 |
| golang.org/x/term | v0.48.0..v0.49.0 | v0 |
| golang.org/x/tools | v0.53.0..v0.54.0 | v0 |
| google.golang.org/grpc | v1.84.0..v1.84.1, v1.85.0..v1.85.1 | patch |
| google.golang.org/grpc | v1.84.1..v1.85.0 | minor |

grpc shows why a new release is not always "newest known to new": the
sample ended at v1.84.0, v1.85.0, and the index saw v1.85.1 and v1.84.1
(a back port to the 1.84 line) 17 seconds apart on 2026-12-09. v1.84.1 sits between
the two, so the sample pair v1.84.0..v1.85.0 is replaced by two pairs,
and `watch` lists it under "sample pairs split by a back port". Full
output and progress in
[docs/results/watch-2026-12-10.md](docs/results/watch-2026-12-10.md).
These pairs are listed, not analysed; `diff` or `history` on them is the
next step.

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

# every symbol of another module your project references, file:line:col
# (exit 3 if a package does not type-check); -tests adds _test.go files
./bin/semver-drift usage ~/src/myproject
./bin/semver-drift usage -json -tests .

# would upgrading a dependency break your code: the used symbols that
# change incompatibly, file:line:col (exit 1 if any, 3 unknown, 0 safe);
# takes the diff flags (-cache, -proxy, -sumdb, -store) and -json, -tests
./bin/semver-drift impact golang.org/x/tools@v0.36.0 .

# new releases of sampled modules since a time, from index.golang.org:
# the pairs data/sample does not have yet, with the step and when the index
# saw them. -since takes RFC 3339, a date (midnight UTC) or a duration back
# from now; the last line gives the -since for the next run
./bin/semver-drift watch -since 2026-12-08
./bin/semver-drift watch -since 48h -json

# local API for the extension (loopback only); it reads the same store
# and so keeps earlier results across restarts
./bin/semver-drift serve
curl 'http://127.0.0.1:7070/api/v1/history?module=github.com/spf13/cobra'
# every stored pair of a module with its changes, sample or not, never analyses
curl 'http://127.0.0.1:7070/api/v1/history/stored?module=github.com/spf13/cobra'
# impact over http needs the project dir allowed when the server starts
./bin/semver-drift serve -projects ~/src
curl -G http://127.0.0.1:7070/api/v1/impact --data-urlencode dir=$HOME/src/myproject \
  --data-urlencode module=golang.org/x/tools --data-urlencode to=v0.36.0

# tests
go test ./...
(cd extension && npm test)
node --test scripts/capture/frames.test.mjs

# the two images at the top of this readme, from real runs (needs Google
# Chrome, ffmpeg, Node 22+ and the study store in .cache; port 7070 free)
make readme-images

# measurements
go run ./cmd/bench          # offline fixture
go run ./cmd/bench -real    # the six hand-picked real pairs
go run ./cmd/bench -sample data/sample/releases.json -pairs 30 -seed issue-15 -n 3   # pairs drawn from the sample

# raw diff warnings against usage matched ones on real upgrades of the
# sample modules, each checked with go build (needs network; -steps,
# -jobs, -limit; finished cases are kept so a rerun resumes, -fresh
# measures again)
make warnings

# impact against go build on the pinned projects in data/eval/consumers.json:
# go get each upgrade in a temp copy, build before and after (needs network;
# -candidates, -jobs, -limit; finished upgrades are kept, -fresh measures again)
make eval

# agreement of the study verdicts with data/labels.csv (offline);
# -draw prints the seeded pairs to label
go run ./cmd/agree

# rebuild the committed sample from the proxy and deps.dev
go run ./cmd/fetchdata -out data/sample
```

The extension (Chrome 116 or later): open `chrome://extensions`, enable
developer mode, "Load unpacked" and pick `extension/`. With
`semver-drift serve` running, open a module page on pkg.go.dev and click
the semver-drift toolbar button. The side panel shows the release
timeline and the removed and changed symbols of one release, grouped by
package. It starts on the version in the page URL (`.../zap@v1.15.0`),
else the newest breaking release, else the newest analysed one. Click a
dot or use the release list to pick another; a pair that is not analysed
yet is analysed by the server when picked (both zips are downloaded).

### Releases

Each `v*` tag runs `.github/workflows/release.yml`, which attaches
`semver-drift_<version>_<os>_<arch>` archives for linux/amd64 and
darwin/arm64 (`.tar.gz`) and windows/amd64 (`.zip`), the extension as
`semver-drift-extension_<version>.zip` (unzip it and "Load unpacked" the
folder), `SHA256SUMS`, and the version's CHANGELOG section as the release
text. The same files can be built locally:

```
go run ./cmd/release -tag v1.0.0 -out dist
(cd dist && shasum -a 256 -c SHA256SUMS)
```

`cmd/release` stops before building if the tag is not the newest version
heading in CHANGELOG.md or not the version in `extension/manifest.json`,
so a tag cannot be released without its changelog entry. The binaries are
built with `CGO_ENABLED=0` and `-trimpath`.

## Limitations

- Only type-level changes are seen. A function that keeps its signature but
  changes behaviour is reported as compatible.
- apidiff's rules are stricter than "your code still compiles": adding a
  method to an interface breaks only code that implements it, and adding a
  field can break only unkeyed struct literals. `impact` narrows
  this down to changes that touch a symbol you use.
- `usage` sees only names written in the code. When your own type is
  passed where a dependency interface is expected, the interface's methods
  are not listed, though adding a method to that interface breaks you. An
  unkeyed struct literal (`dep.Point{1, 2}`) lists `Point` but not its
  fields, though adding a field breaks it. Only the host build
  configuration is loaded, so files behind other build tags or GOOS values
  are not read. `g.Lock()` on a dependency type that embeds `sync.Mutex`
  lists the embedded field `Guard.Mutex` but not `Lock`, which belongs to
  the standard library.
- `impact` ties a new interface method to every line that names the
  interface. That catches `var s dep.Source = myType{}` but over-warns a
  line that only holds a value the library made, and misses your type
  passed straight to a function that takes the interface (no name is
  written). It compares the proxy releases even when `go.mod` replaces
  the module (it prints a note), reads only the module's own `require`
  line (not what a workspace or another dependency selects), and refuses
  downgrades.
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
- `watch` sees only what the index lists: a version enters the index when
  someone first asks the proxy for it, so a release nobody has fetched yet
  is missing. It does not read retractions (the sample does, from the
  newest go.mod), so a release retracted after it was published still
  shows up as a new pair. It reads every module in the feed and keeps the
  sampled ones, since the index has no per-module query; from 2026-12-08
  to 2026-12-10 that was about 3,900 versions an hour, so a week back is
  roughly 330 pages and 13 minutes at the speed above.
- `history` analyses every pair the proxy lists, including v0 steps; there
  is no option yet to limit it to recent releases. A module with hundreds
  of releases takes minutes on the first run.
- Timings depend heavily on the shared Go module cache and the network.
- On the hand-labelled pairs, apidiff's "breaking" meant "callers break"
  in only 8 of 20 cases (above). Constant value changes and interface
  methods users cannot implement are the main over-warnings.

- The warning measurement applies one dependency bump at a time, while
  real releases often move several together, so a break inside another
  dependency can appear that the real release never had (2 of the 4
  failed builds). It builds only linux/amd64 without cgo and without
  tests, skips consumers whose `go.mod` replaces modules with directories
  of their repository, and when a dependency package fails to compile,
  the consumer packages that import it are not compiled, so their errors
  are not counted.
- The evaluation has only 5 real breaks among 88 upgrades, so recall has a
  wide interval. It matches a compiler error to a reported line when both
  sit in the same statement; a removed package fails at the import line,
  which `impact` never reports, and a build that stops at an import says
  nothing about the other lines. Consumers are 17 hand-picked projects,
  not a random sample, and upgrades go to the newest release Go 1.23.4
  can apply, not the newest release.

## What I learned

Every number here is from the Results section above.

- A minor or patch release often makes some incompatible change. Over
  the sample, the v1+ patch and minor pairs that could be analysed were
  361 breaking and 334 compatible (590 more unknown), a breaking share of
  51.9% (48.2%-55.6%), against 25.3% for v0 pairs, which promise nothing.
  Patch pairs were at 42.7% and minor pairs at 65.9%. Three modules hold
  much of it: grpc 133, ginkgo/v2 72 and gomega 70 of the 361.
- "Incompatible" is not "your build breaks". On 40 hand-labelled pairs,
  20 of 20 compatible verdicts held up but only 8 of 20 breaking ones
  broke ordinary callers. Most of the other 12 were a version constant
  changing value or a method added to an interface nobody outside
  implements. So the 51.9% is an upper bound on real breakage, not an
  estimate of it.
- Matching against what a project uses is what makes the tool useful. On
  130 real upgrades, the raw diffs reported 801 incompatible changes and
  usage matching kept 14 (98.3% fewer), and it still caught every broken
  line in the projects' own code (3 of 3). On 88 `go get` upgrades of 17
  pinned projects, `impact` warned on 11 and all 5 real breaks were among
  them; a raw diff warned on 43. Precision was 45.5% against 11.6%.
- Small numbers of real breaks make recall hard to claim. 5 breaks give a
  recall interval of 56.6% to 100%, so "no misses" is weak evidence.
- Per line the tool is noisy: 80 reported lines, 1 real break. One
  constant (`protoimpl.MaxVersion`) named in every generated `.pb.go` file
  made 58 of the 79 false lines.
- Real data breaks tools before it breaks hypotheses. The first run on
  real testify releases crashed apidiff on type aliases. Turning
  alias nodes off and making a crash an `unknown` verdict let the whole
  sample run (0 crashes over 2369 pairs), but it costs accuracy: an alias
  is compared as the type it names, so cobra's `CompletionFunc` turning
  into an alias and golang/protobuf's `proto.Message` alias (2 pairs) were
  reported as breaks that the hand labels rejected.
- Type-level analysis has hard limits, and the evaluation found them.
  A function that keeps its signature but changes behaviour is invisible.
  2 of the 4 failed builds in the warning measurement broke inside another
  dependency, which no match on the project's own references can see. A
  removed package fails at the import line, which is not a symbol
  reference; 4 upgrades stopped there, and their 118 reported lines were
  never compiled. And 1062 of the 2369 study pairs are `unknown`, 519 of
  them because the release needs a newer Go than the one that ran it.
- Where the time goes: loading and type-checking a release, not diffing.
  With dependencies already local a pair takes about 1.2 s cold and 0.8 s
  cached, and the diff is under 0.2 ms at the median.

## Next steps

Each step names the Results number it should move.

- Split apidiff's rules by severity. Without "constant changed value" and
  "struct lost comparability", 5 of the 6 upgrades `impact` wrongly warned
  on would be silent and the 5 breaks would still be warned; that would
  also remove the 58 `MaxVersion` lines.
- Report the import line when a whole package is removed, so the 4
  `promlog` upgrades point at the line the compiler rejects.
- Apply upgrades the way `go get` and real releases do, several modules
  together, so the 2 breaks inside another dependency in the warning
  measurement either go away or become visible.
- Check whether a newer `golang.org/x/exp/apidiff` handles type aliases.
  If it does, turn alias nodes back on and run `agree` again: the 2
  golang/protobuf pairs and cobra's alias pair should flip to compatible.
- Run the study again with a newer Go to shrink the 519 "needs newer go"
  unknowns, and with `GOOS=windows` for the 140 "other platform" ones.
- Add consumers to the evaluation until there are many more than 5 real
  breaks, so the 56.6%-100% recall interval narrows; then a second person
  labels the 40 pairs, since one person labelled them with the tool's
  output in view.
- Analyse the 13 new pairs `watch` found and add them to the sample, then
  tag a `v1.0.0` release.

## Licence

MIT for this code. Module sources analysed by the tool keep their own
licences and are never committed. deps.dev data: see docs/DATA.md.
