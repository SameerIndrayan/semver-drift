# How semver-drift works

This note explains the method without assuming you write Go. Think of it as
a measurement pipeline: define the population, collect observations, apply a
labelling rule, and count.

## 1. Versions and the promise semver makes

A Go module release has a version like `v1.4.2` = major.minor.patch.
Semantic versioning (semver) attaches a promise to each kind of step:

| Step | Example | What may change in the public API |
|---|---|---|
| patch | v1.4.2 -> v1.4.3 | nothing (bug fixes only) |
| minor | v1.4.3 -> v1.5.0 | additions only; nothing removed or changed |
| major | v1 -> v2 | anything; Go requires a new module path (`.../v2`) |
| v0 | v0.3.1 -> v0.4.0 | anything; before v1.0.0 there is no promise |

So a *violation* is an incompatible change in a patch or minor step of a
module at v1 or later. Changes in v0 steps are counted separately because
nobody promised otherwise.

What is left out, and why:

- **Pre-releases** (`v1.5.0-rc.1`) and **pseudo-versions**
  (`v0.0.0-20240101120000-abcdef123456`, a commit without a tag) are not
  releases people are told to rely on.
- **`+incompatible`** versions are v2+ tags of modules that never adopted a
  `/v2` path; they live outside the normal rules.
- **Retracted** versions: authors can mark a release as withdrawn in the
  `go.mod` of a later release (`retract v1.0.5`). The go command reads the
  retractions from the highest release, and so does this tool.

- **Versions from another major line.** In Go, v2 and later of a module
  live at a different path (`github.com/robfig/cron/v3`, or
  `gopkg.in/yaml.v2` on gopkg.in). Each path is treated as its own module:
  only tags whose major matches the path count, so a step from one major
  line to another never appears as a pair.

Two real examples of how much these filters matter, both checked by hand in
`internal/versions/reallists_test.go`:

- `github.com/prometheus/common` lists 134 versions. Its authors pushed
  v1.x tags by accident and retracted all 36 of them (plus v0.50.0). With
  the retractions the module contributes 96 v0 pairs and no promised pair;
  ignoring them would add 20 minor and 14 patch pairs that nobody meant as
  releases.
- `github.com/coreos/go-oidc` has only `+incompatible` tags, and Kubernetes
  pins `v2.2.1+incompatible`. It is in the sample but contributes no pair.

After filtering, releases are sorted by semver order (not by date, and not
by string order: `v1.10.0` comes after `v1.9.0`) and each neighbouring pair
becomes one observation.

## 2. What counts as an incompatible change

The *exported API* of a Go package is every name starting with a capital
letter: functions, types, methods, fields, constants, variables. A change is
incompatible if some correct program that uses the old API could stop
compiling with the new one. Examples from the hand-written fixture in
`testdata/fixtures/shapes`:

- removing `func Legacy()` - callers break;
- changing `Scale(s Shape, f int)` to `f float64` - a call with an `int`
  variable breaks;
- adding a method to interface `Shape` - other people's types that
  implemented `Shape` no longer do;
- turning untyped constant `Pi = 3.14159` into `Pi float64 = 3.14159` -
  `var x float32 = units.Pi` breaks;
- renaming `Circle` to `Disc` - the old name is gone (shows up as one
  removal and one addition).

Adding a new function or a new struct field counts as compatible.

The rules are applied by `golang.org/x/exp/apidiff`, written by the Go team.
It needs fully type-checked packages, so the tool:

1. downloads the release's source zip from the module proxy;
2. checks that the zip is the one that was published (section 3 below);
3. checks every entry before writing it (no `../` paths, no symlinks, no
   duplicates that differ only by case, size limits);
4. runs the Go type checker on every package other modules can import
   (packages under `internal/` are skipped: nobody else can import them).
   Nothing from the module is executed: cgo is off and only `go list` and
   the type checker run.

## 3. Is the download the code that was published?

The proxy is a cache run by Google. If it, or anything between it and us,
served altered code, every number afterwards would describe code nobody
published. The go command guards against this with the checksum database
(sum.golang.org), and so does this tool.

- **Fingerprint.** The `h1:` hash of a release is a SHA-256 over a list of
  "SHA-256 of each file, then its name". Change one byte of one file and the
  fingerprint changes. It is the value you see in `go.sum` files; the unit
  test in `internal/fetch` recomputes one by hand with `shasum` and
  `base64`.
- **Write-once public record.** The first time anyone fetches a release,
  sum.golang.org records its fingerprint in an append-only log. Each answer
  carries a signed summary of the whole log (a Merkle tree head) and a proof
  that the record is in it. The client (`golang.org/x/mod/sumdb`) checks the
  signature with a key built into the go command, checks the proof, and
  checks that every summary it has seen extends the previous one, so the
  database cannot show different histories to different people without
  being caught.
- **The comparison.** The tool hashes the downloaded zip and compares it
  with the recorded fingerprint before extracting a single file.

Three outcomes: the fingerprints match (continue), they differ (the zip is
deleted and the pair is `unknown`, with both fingerprints in the error), or
no verified answer is available because the database is down or does not
know the module (`unknown`, with the reason). Checked on the real services
for cobra v1.8.0: the proxy zip and sum.golang.org both give
`h1:7aJaZx1B85qltLMc546zn58BxxfZdR/W22ej9CFoEf0=`; after one line was
appended to `cobra.go` inside the cached zip, the pair came out `unknown`.

## 4. Three possible verdicts per pair

- **compatible** - both releases type-checked and apidiff found no
  incompatible change;
- **breaking** - at least one incompatible change;
- **unknown** - either release failed to download, did not match the
  checksum database (or could not be checked against it), did not
  type-check, or apidiff itself failed.

"Unknown" is never counted as compatible. If it were, every release that is
hard to analyse would quietly lower the break rate. Reporting the number of
unknowns next to the rate keeps the denominator honest.

## 5. Remembering results between runs

The study will analyse a few thousand pairs at about a second each, and the
server is restarted whenever the laptop is. So each finished report is
written to a file named after its pair, for example
`reports/github.com/spf13/cobra/@pairs/v1.7.0..v1.8.0.json`. Upper-case
letters in module paths are written as `!` plus the lower-case letter (as
the module proxy does), because macOS and Windows treat `Foo` and `foo` as
the same file name.

Think of it as a lab notebook with rules about which entries can be
trusted:

- **Only final answers are written down.** A pair that came out
  `unknown` may have failed because a server was down for a minute, so it
  is tried again next time instead of being recorded.
- **A half-written page is never read.** The file is first written under a
  temporary name and then renamed; a rename is all-or-nothing, so a crash
  leaves either the old file or the new one.
- **A page that does not add up is thrown away.** When reading, the file
  must be valid JSON with the current format number, name the same module
  and versions as the file name, have the step that the two versions imply,
  and say "breaking" exactly when it lists an incompatible change. A file
  that fails any check is deleted and the pair is analysed again.

Measured on 2026-12-08 for cobra v1.7.0 -> v1.8.0: 2.52 s for the first
run, a median of 5.6 ms for the five runs after it. When the file was cut
off in the middle, the next run printed
`re-analysing ...: corrupt stored report: unexpected end of JSON input`
and wrote a good file again.

## 6. One module's full record: `history`

`semver-drift history <module>` turns one module into a small dataset: one
row per consecutive pair of releases, and a summary table. It is the unit
the extension shows and the unit the study will repeat over every sampled
module.

1. **Population of releases.** The release list comes from the proxy and
   goes through the same filters as section 1 (only this path's major, no
   pre-releases, pseudo-versions or retracted versions), sorted in semver
   order.
2. **Observations.** Each neighbouring pair is one observation, labelled
   with its step (patch, minor, v0, ...) and analysed as in sections 2-5.
   Releases are the nodes of a chain, pairs are its links: n releases give
   n - 1 pairs, and every release except the first and last is in two
   pairs.
3. **Running several at once.** Most of the time per pair is waiting for
   downloads and for `go list`, so several pairs run in parallel, at most
   `-jobs` (default 4) at a time. Two pairs that share a release take turns
   on it: the first one downloads and type-checks it, the second gets the
   loaded result, so no release is processed twice. Results are put back
   in release order before printing, whatever order they finished in.
4. **Summary.** Counts of compatible, breaking and unknown pairs, overall
   and per step, and the number of *violations* (breaking patch or minor
   pairs of a v1+ module). Unknown pairs stay in the counts as their own
   column, as in section 4.

A worked example, the hand-written fixture `testdata/fixtures/tally`
(three releases):

| pair | step | what changed | verdict |
|---|---|---|---|
| v1.0.0 -> v1.0.1 | patch | a bug fixed inside a function body | compatible |
| v1.0.1 -> v1.1.0 | minor | `Add(d int)` became `Add(d int64)`; `Reset` and `Sum` added | breaking, a violation |

Summary: 2 pairs, 1 compatible, 1 breaking, 0 unknown, 1 violation; patch
1 pair (0 breaking), minor 1 pair (1 breaking). The test in
`internal/history` checks exactly these values, and the command test checks
the printed timeline line by line.

On real data (2026-12-08), github.com/spf13/cobra has 27 releases and 26
pairs: 19 compatible, 7 breaking, 0 unknown, 3 violations. One of those
three (v1.9.1) comes from the alias blind spot in section 9, which is why a
count like this is a starting point for the compile check, not a final
answer. Running all 26 pairs took about 21 s one at a time and about 11 s
with 4 at a time; 8 at a time was no faster.

The command exits with 1 if any pair is breaking, otherwise 3 if any pair
is unknown, otherwise 0, so a script can tell "clean record" from "broken
promise" from "incomplete record".

## 7. The sample (population)

The modules are the direct dependencies listed in the `go.mod` of
Kubernetes v1.31.0, minus Kubernetes' own modules. That is a reproducible
rule, but it is a *convenience sample*: modules one big infrastructure
project chose, which may be better maintained than the average module.
Results should be read as "among these 76 modules", not "in Go".

## 8. Planned: from "the API changed" to "your build breaks"

A raw diff over-warns: if `Legacy` was removed but you never call it, the
upgrade is safe for you. The planned `usage` step lists every dependency
symbol your code references (with file and line), and `impact` intersects
that list with the diff. The evaluation will apply real upgrades to pinned
open-source projects, run the compiler, and compare:

- *precision* = of the upgrades we flagged as breaking, the share that
  really failed to compile;
- *recall* = of the upgrades that really failed, the share we flagged.

## 9. Blind spots

- Behaviour changes with the same signature are invisible.
- Only one build configuration (the host OS and architecture, no build
  tags) is checked; a symbol defined only in `foo_windows.go` is not seen on
  Linux.
- Type aliases are resolved to their target before comparison (a workaround
  for an apidiff crash), so a named type that becomes an alias of a function
  type is reported as a change, though most code that uses it still
  compiles.
- Some incompatible changes in apidiff's sense (adding an interface method,
  a type losing comparability) break only rare kinds of use.
