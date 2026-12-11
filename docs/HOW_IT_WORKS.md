# How semver-drift works

This note explains the method without assuming you write Go. Think of it as
a measurement pipeline: define the population, collect observations, apply a
labelling rule, and count.

To see the whole method on one small case first, with every step
checked by hand, read [WORKED_EXAMPLE.md](WORKED_EXAMPLE.md).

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

## 8. From "the API changed" to "your build breaks"

A raw diff over-warns: if `Legacy` was removed but you never call it, the
upgrade is safe for you. So the second half of the tool looks at your own
code instead of the library's. It has two steps, both built.

**Step 1, `usage`: which library names does my code use?** Think of it as
building an index from a text: for every word in your program that refers
to something defined in another module, write down where it is (file,
line, column) and what it refers to (module, package, name). The Go type
checker already knows what each name refers to, so the tool loads your
module with `go/packages`, which runs the type checker, and reads its
answer for every identifier. Names from your own module and from the
standard library are dropped.

The hard part is that the name you write is not always the name that is
defined. Four cases, each in the hand-checked fixture
(`testdata/fixtures/usage`):

| You write | What it really is | Why it matters |
|---|---|---|
| `s.Hello()` where `kit.Server` embeds `kit.Base` | `Base.Hello`, reached through the field `Server.Base` | `Hello` is defined on `Base`. If `Base` drops `Hello`, or `Server` stops embedding `Base`, this line breaks, so both are recorded |
| `start := s.Start` (no call) | `Server.Start`, as a *method value* | same symbol as a call; marked so a reader knows why there are no parentheses |
| `kit.Box[string]{...}`, `b.Get()`, `kit.Map(xs, f)` | `Box`, `Box.Get`, `Map`, with the type arguments (`string`; `int, string` inferred) | a generic is one definition used with many types; the diff talks about the definition, so `Box[string].Get` and `Box[int].Get` both map to `Box.Get` |
| `kit.Handle` where `type Handle = Server` | `Server`, written as `Handle` | an *alias* is a second name for the same type. A change to `Server` reaches you through it, and removing the alias breaks you too, so both names are kept |

The fixture has 21 references; every line and column in the test was
counted by hand from the source file (a tab counts as one column). The
same tests pass whether Go represents aliases as their own nodes or not,
which matters because this module turns alias nodes off for apidiff
(section 9).

On this repository itself, `usage` finds 135 references to 74 symbols in
three modules; only 8 of those symbols belong to apidiff (README,
"Usage on this repository").

**Step 2, `impact`: which of those names does the upgrade break?** Take
the list from step 1 and the list of incompatible changes from the diff
(old version = the one your `go.mod` requires, new = the one proposed),
and keep a reference when it is hit by a change. It is a join of two
tables on (package, symbol), with three extra rules because a change to
one name can break a different name:

| Change | References it hits | Example |
|---|---|---|
| symbol `S` removed or changed | the ones naming `S` | `Parse` gains a parameter, `meter.Parse(...)` breaks |
| type `T` removed or changed | also every `T.X` (fields, methods) | `T` deleted, so `t.Name` cannot compile either |
| whole package removed | every reference into it | |
| interface `I` gained method `M` | the ones naming `I` | `var s meter.Source = fixed{}` breaks because `fixed` lacks `Close` |

A removed method does not hit its type (`Base.Label` gone does not break
`meter.Base{}`), and a new interface method does not hit calls of the
other methods (`src.Read()` still works). apidiff reports one removed
promoted method once per type that carries it (on `Base` and in the
method sets of `Sensor` and `*Sensor`); impact counts it once.

On the fixture (`testdata/fixtures/impact`) this gives 4 hits out of 12
references and 5 incompatible changes: the unchanged `Format` and the
removed but unused `Max` are left out. The real compiler, after moving the
fixture to the new version, fails at the same four lines. On this
repository the x/tools v0.28.0 -> v0.36.0 diff has 3 incompatible
changes and none hits (README, "Impact on this repository"): that is the
over-warning a raw diff would give.

The exit code is 1 when anything is hit, so a CI job can run `impact`
before merging an upgrade. Section 12 applies real upgrades to pinned
open-source projects, runs the compiler, and measures precision and recall.

What the two steps cannot see is listed in section 9.

## 9. Blind spots

- Behaviour changes with the same signature are invisible.
- Only one build configuration (the host OS and architecture, no build
  tags) is checked; a symbol defined only in `foo_windows.go` is not seen on
  Linux.
- Type aliases are resolved to their target before comparison (a workaround
  for an apidiff crash), so a named type that becomes an alias of a function
  type is reported as a change, though most code that uses it still
  compiles.
- `usage` only sees names written in the code. Your type satisfying a
  library interface, and the fields of an unkeyed struct literal
  (`dep.Point{1, 2}`), leave no name behind, so a new interface method or
  a new struct field that breaks them cannot be matched to a line.
- `impact`'s interface rule is a guess in both directions: it flags a
  line that names the interface even when the value there came from the
  library (no break), and it misses your type passed straight into a
  function that takes the interface (no name written, nothing to match).
- Some incompatible changes in apidiff's sense (adding an interface method,
  a type losing comparability) break only rare kinds of use.
- With aliases resolved, apidiff can pair a type with a function of the
  same name. `golang/protobuf`'s `proto.Message` (an alias of
  `protoiface.MessageV1`, next to a function `proto.MessageV1`) is reported
  as "changed from type to func" in every v1.4+ pair, though nothing
  changed. Section 10 found this.

## 10. Checking the tool against hand labels

apidiff answers "is there *any* code that compiles against the old release
and not the new one?". A person upgrading cares about a narrower question:
"does the code people normally write against this library still compile?".
To measure the gap, 40 release pairs were labelled by hand.

**Which pairs.** `go run ./cmd/agree -draw` takes the finished study
(`data/results/study.json`), keeps v1+ patch and minor pairs with a
verdict (unknown pairs have nothing to compare), and draws 20 the tool
called breaking and 20 it called compatible, at most 2 of each verdict per
module. The order is the sha256 of a seed (`issue-6`) and the pair name, so
the pick is repeatable and not chosen by hand. Drawing the same number from
each verdict is a *stratified* sample: it says a lot about each verdict
separately, but the overall agreement it gives is not the agreement over
all study pairs (there, breaking and compatible are not 50/50).

**The label rule.** `breaking` means some ordinary use of the old release
fails to compile against the new one: calling a function or method,
naming a type, reading a field, writing a keyed struct literal, or
implementing an interface the module expects users to implement (a gRPC or
CSI service interface, say). These do not count: a constant changing value
(`VERSION = "2.9.7"` to `"2.10.0"`), adding a method to an interface users
cannot or are not meant to implement (protobuf's descriptor interfaces have
an unexported method for exactly this reason), unkeyed struct literals,
and storing a function in a variable of an exact function type. Each label
in `data/labels.csv` has a note naming the symbols that decided it. Notes
come from reading the release's changelog (when the zip has one) and the
diff of its non-test Go files in the extracted sources.

**What is computed** (`go run ./cmd/agree`, written to
`data/results/agreement.md` and `.json`):

- the 2x2 table of tool verdict against label;
- agreement = pairs where both say the same / pairs compared, with a 95%
  Wilson interval;
- Cohen's kappa = (observed agreement - chance agreement) / (1 - chance
  agreement), where chance agreement is what two raters would reach if they
  answered independently with the same overall rates. 0 means no better than
  chance, 1 means perfect;
- per verdict: of the pairs the tool calls breaking, the share that break
  callers (this is the tool's precision for "breaks callers"), and of the
  pairs it calls compatible, the share that really are;
- every disagreement with its note.

**Worked check.** For two labels the claim was checked with the compiler: a
small program using `cron.WithParser(cron.NewParser(...))` built against
robfig/cron v3.0.0 and v3.0.1, and one using every changed cobra completion
API (`ValidArgsFunction`, `RegisterFlagCompletionFunc`,
`GetFlagCompletionFunc`, `FixedCompletions`, `InitDefaultCompletionCmd()`)
built against cobra v1.8.1, v1.9.0 and v1.9.1, all without error.

**Limits.** One person labelled, without a second rater, and with the
tool's change list visible, which can anchor the label. The breaking label
counts any existing caller, even of a package almost nobody imports
(`corefile-tool/cmd`) or of an API marked experimental (grpc `orca`).
Only the host build is compared, so for the Linux-only
`opencontainers/selinux` the tool saw the stub and the label comes from
reading `selinux_linux.go`.

## 11. How many warnings does usage matching remove, and what does it miss?

Section 8 says a raw diff over-warns. This section puts a number on it,
and checks the matching against the compiler instead of against my own
reading.

**Which projects and which upgrades.** The "consumers" are the modules of
the sample (section 7), each pinned at a real release. A consumer's own
history gives real upgrades: when release `vN+1` requires a newer version
of a dependency than `vN` did, its maintainers made that upgrade. So for
every consumer, newest release first, `cmd/warnings` compares the `go.mod`
of each release with the one before and keeps every direct requirement
that moved to a higher tagged release. Each such bump is one *case*: take
the code of `vN` and move only that one dependency to the version `vN+1`
chose. At most 2 release steps per consumer are used (the newest ones that
upgrade something), so one big project cannot fill the table. Steps whose
`go.mod` needs a newer Go than the one here (1.23.4), and bumps to
dependency releases that do, are skipped, because the build could not
even start. That gave 196 cases from 80 release steps of 42 consumers.

**What is done for each case.**

1. Download the consumer release through the proxy (checked against the
   checksum database like every other download) and copy it to a work
   directory.
2. Ask the go command which version of the dependency the build list
   really selects (another requirement can already pull it higher than
   the `go.mod` line says). The diff starts from that version.
3. `go build ./...` before the upgrade. If this fails, the case is
   *baseline-fails* and is left out: a project that does not build here
   cannot tell us anything about the upgrade.
4. `usage` on the consumer, the diff of the dependency, `impact` on both
   (sections 8 and 2).
5. `go mod edit -require=dep@new`, then `go build -gcflags=-e ./...`
   again (`-e` asks the compiler for every error, not the first ten).
6. Compare: a compiler error on a line `impact` reported is *predicted*;
   an error on any other line of the consumer is *missed*; an error in a
   file of another module is counted on its own, because looking at the
   consumer's code can never point at it.

Everything is built with `CGO_ENABLED=0`, `GOTOOLCHAIN=local` and
`GOOS=linux` (Kubernetes runs on Linux, and on macOS several of these
projects do not even compile). The diffs of this command use the same
platform, so they are kept in their own report store.

**The two numbers.**

- *Reduction* = 1 - (changes some reference hits) / (incompatible changes
  in the diffs), summed over measured cases. A raw diff warns about every
  incompatible change; matching warns only about the hit ones.
- *Missed breaks* = upgrades whose build failed but where `impact`
  reported nothing, and compiler error lines that `impact` did not report.

**Worked example (from the fixture test).** The impact fixture's diff has
5 incompatible changes and 4 of them hit the app, so reduction there is
1 - 4/5 = 20%. The compiler after the upgrade fails on 4 lines (15, 20,
23, 24 of `main.go`), all of which `impact` reported, so 4 predicted and
0 missed. `TestFixtureAgainstCompiler` runs that real `go build` and
checks exactly these numbers.

**Result** (README, "Warning reduction on real upgrades"): over 130
measured upgrades the raw diffs list 801 incompatible changes and only 14
of them touch code the consumers use (98.3% fewer). 4 upgrades really
broke the build. In the two where the consumer's own code broke, all 3
broken lines were reported. The other two broke inside *another*
dependency of the consumer, which matching cannot see.

**Limits of this check.**

- A case changes one dependency while the real release often changed
  several together. Both "broke inside another module" cases are of this
  kind: hcsshim v0.15.0 raised `containerd/cgroups/v3` in the same
  release as `runtime-spec`, and protobuf v1.33.0 broke `golang/protobuf
  v1.5.3`, which `golang/protobuf v1.5.4` fixed by moving to protobuf
  v1.33.0.
- When a dependency package stops compiling, the go command does not
  compile the consumer packages that import it, so errors those packages
  would have had are not seen.
- Only non-test code on linux/amd64 is built, matching `usage` without
  `-tests`.
- 60 of 196 cases could not be measured: 49 because the consumer's
  `go.mod` replaces a module with another directory of its repository
  that holds a separate module, so the module zip does not contain it
  (OpenTelemetry and etcd siblings, a vendored selinux copy in runc), and
  11 because a package needs cgo (runc's `nsenter`). 6 more had a diff that could not be made.
- Few real breaks (4) means the missed-break count is a small sample,
  not a rate.

## 12. Precision and recall against the compiler

Section 11 used the sample modules as their own consumers. This section
asks the question a user of `impact` has: on someone else's project, when
`impact` says "this upgrade breaks you", is it right, and when it is
silent, is it safe? The compiler is the ground truth.

**The projects.** 17 well-known open-source Go projects (helm, caddy,
controller-runtime, node_exporter and others, list in
`data/eval/consumers.json`). Each is *pinned*: fixed at its newest release
published before 2024-07-01, so the run can be repeated and there are about
two years of newer dependency releases to upgrade to. They were picked by
hand from projects whose release `go.mod` the local Go 1.23.4 can build and
that do not point `replace` directives at directories outside the module.
So this is a convenience sample, not a random one.

**The upgrades.** For each project, every direct requirement that is one of
the sample modules (section 7) and has a newer release. The target is the
newest release whose own `go.mod` Go 1.23.4 accepts; `go get` tries up to 6
of them, newest first, and the first it accepts is used. That gave 93
upgrades.

**What is done for each upgrade.**

1. Download the project release through the proxy (checksum-verified like
   every other download) and copy it to a temp directory.
2. `go build ./...` once per project before any upgrade, with cgo off, no
   tests, no `go generate`, linux/amd64. Then `usage` on that copy.
3. For each upgrade, a fresh copy and `go get dep@version`. Unlike section
   11, `go get` also moves other modules when the new release needs them,
   which is what a user's upgrade really does.
4. Compare `go list -m all` before and after. For every module that moved
   and that the project's own code references, diff the old and new
   version and run `impact`. The prediction is the union of their lines.
5. `go build -gcflags=-e ./...` again with module lookup turned off
   (`GOPROXY=off`, after `go mod download`), so an import of a package that
   no longer exists is an error at the import line instead of a search for
   a newer module.

**Matching a line to an error.** The compiler does not always point at the
line `impact` names. In caddy, `impact` names the line with
`interpreter.NewCall(`, the start of a call over several lines, and the
compiler complains about the argument two lines below. So a compiler error
counts for a reported line when it sits in the same *statement*: the tool
parses the file and takes the innermost statement that covers the reported
line, cut at the opening brace for `if`, `for` and `switch` so a header
does not take in its whole block. `TestFixtureAgainstCompiler` in
`internal/eval` splits the fixture's `meter.Parse` call over three lines,
runs the real compiler, and checks that the error (on the argument line)
is matched by this rule and missed by an exact-line rule.

**The confusion tables.** Two levels.

- *Per upgrade.* Prediction: `impact` reports at least one line. Truth:
  `go build` fails after the upgrade. Each upgrade lands in one of four
  cells: true positive (warned, fails), false positive (warned, builds),
  false negative (silent, fails), true negative (silent, builds). The same
  table is made for a raw diff, which warns whenever a moved module the
  project uses has any incompatible change.
- *Per line.* True positive: a reported line with an error in its
  statement. False positive: a reported line that compiles. False negative:
  an error line in the project's own code with no reported line around it.
  There is no "true negative" (every line nobody reported that compiles),
  so only precision and recall make sense here.

precision = TP / (TP + FP), "when it warns, how often is it right";
recall = TP / (TP + FN), "of the real breaks, how many did it warn about".
Each comes with a 95% Wilson interval (section 17), which matters here
because the counts are small.

One more rule: when an import cannot be resolved, `go build` stops before
type-checking any package. Then the other reported lines were never
compiled, and counting them as false positives would be wrong. Such
builds (4 here) still count per upgrade (the build failed) but are left
out of the line table and listed on their own.

**Worked example (from `TestTally`).** Six measured upgrades: warned and
own code fails; warned and builds; silent and own code fails; silent and
fails only in another module; silent and builds twice. Per upgrade: TP 1,
FP 1, FN 2, TN 2, so precision 1/2 and recall 1/3.

**Result** (README, "Precision and recall against the compiler"): 88 of
93 upgrades measured, 5 broke the build and `impact` warned for all 5
(recall 5/5, interval 56.6%-100%), and it warned for 6 that still built
(precision 5/11). A raw diff also catches all 5 but warns for 43
(precision 5/43). Per line, 1 of 80 reported lines broke. Most false lines
are one constant (`protoimpl.MaxVersion`) named in every generated
protobuf file.

**Limits of this check.**

- 5 real breaks is a small number. The recall interval runs from 56.6% to
  100%: a true recall of 60% would not be surprising with this data.
- A removed package breaks the `import` line, and `impact` reports the
  lines that use the package instead. Those 4 builds are scored per
  upgrade only.
- When a dependency package fails to compile, the go command does not
  compile the project packages that import it.
- 5 upgrades could not be measured because a release of OpenTelemetry or
  go-systemd does not type-check on its own here (section 4: unknown, never
  counted as compatible).
- Only non-test code on linux/amd64 is built, the same configuration
  `usage` loads.

## 13. The API contract and how it is tested

The extension never imports Go code. All it knows about the server is the
JSON it gets back, so the shape of that JSON is a promise, written down in
`internal/server/openapi.yaml`. If a Go field is renamed, the extension
silently shows nothing. The contract test exists to make that a failing
test instead of a blank panel.

**Five endpoints.**

- `/history`: the sample's releases and the verdict of each consecutive
  pair so far.
- `/history/stored`: every pair of one module that has a report on disk
  (section 5), with its changes and totals per step. It reads files only,
  so it is fast and works for any module the CLI or the study analysed.
  The pairs need not be consecutive (a `diff` of v1.0.0 against v1.5.0 is
  stored too), so its totals describe "what is stored", not the full
  release history.
- `/diff`: one pair, analysed on first request.
- `/impact`: section 8 over HTTP. Because it reads a folder on your disk
  and runs `go list` there, a web page must not be able to point it
  anywhere: the folder must be absolute and inside a directory given to
  `serve -projects`. Symlinks are resolved on both sides first, so a link
  inside an allowed folder that points outside is refused.
- `/health` and `/openapi.yaml`.

**What the schema says.** Each object lists its fields, which of them are
required, and sets `additionalProperties: false` (no other fields
allowed). Enumerations list every value a field can take (verdicts, steps,
error codes). A separate test walks the file and fails if any object
schema leaves `additionalProperties` out, so the strictness cannot quietly
go away.

**How a response is checked.** Think of a form with a list of boxes: for
every request in the test table the test finds the documented response for
that path and status, and checks the body box by box. Is it the right type
(object, array, string, whole number, true/false)? Is every required box
filled? Is there a box the form does not have? Is the value one of the
allowed ones? Numbers are kept exactly as sent, so `2.5` cannot pass as a
whole number. Then two coverage checks: every documented (path, status)
pair must have been produced by some request, and the server's route list
and the file's path list must be the same set.

**Does it catch anything?** Each kind of drift was introduced on purpose
and the test failed with the field path: renaming `from_store`
(`required field "from_store" is missing` and `field "stored" is not in
the schema`), adding a field to `/health`, sending `null` changes,
answering 500 instead of 422, and renaming the `store_off` error code.

**What it does not check.** It checks shapes, not meanings: a handler that
returns the right fields with wrong numbers passes. The numbers are
checked by the handler tests (the impact fixture's four lines, the stored
pair counts worked out by hand) and by the measurements in the README. The
validator understands only the parts of OpenAPI the file uses (`type`,
`required`, `properties`, `additionalProperties`, `items`, `enum`,
`nullable`, `format: date-time`).

## 14. The side panel: which release, which symbols

The extension is a page that Chrome shows in its side panel, next to the
pkg.go.dev tab. It reads the tab's address, asks the local server, and
draws the answer. Everything that decides what to show lives in
`extension/src/logic.js`, which has no browser code in it, so `node:test`
can run it on saved real responses.

**Which module.** A pkg.go.dev address names a package, not a module:
`/go.uber.org/zap@v1.15.0/zapcore` is package `zapcore` of module
`go.uber.org/zap`. The panel tries every prefix of the path, longest
first, and keeps the first one the server knows (section 13's `/history`
answers 404 for the others). The `@v1.15.0` part is kept aside as the
page version.

**Which release.** A release is shown as the pair that ends at it, so
v1.15.0 means "v1.14.1 -> v1.15.0". The first release has no pair and
cannot be picked. The panel starts on, in this order:

1. the page version, if a pair ends at it (even one not analysed yet,
   because the reader asked for that version);
2. else the newest breaking release, the one most worth looking at;
3. else the newest analysed release;
4. else nothing, and the panel says no pair is analysed yet.

For zap that gives v1.15.0 on the page above and v1.16.0 on the page
without a version (the two breaking releases are v1.15.0 and v1.16.0, and
everything after is compatible). For runc, which is in the sample but has
none of its 58 pairs analysed, it gives nothing.

**Grouping the symbols.** The diff of a pair is a flat list of changes,
each with a package, a symbol, a kind and whether it is incompatible. The
panel puts them in buckets by package and, inside each package, splits
them into removed (`removed`), changed (`signature-changed`,
`type-changed`, `other`) and added. Added symbols cannot break anyone, so
they are only counted, and a package with nothing but additions is left
out of the list. Packages and symbols are sorted as plain strings, so
`Uint8Type` comes after `Uint64Type`. A change with an empty symbol is a
whole package and is shown as "(whole package)".

Checked by hand on zap v1.14.1 -> v1.15.0: the file has 20 changes. The
root package has 1 changed (`SamplingConfig`, no longer comparable) and 2
added; `zapcore` has 10 changed and 7 added. The 10 are `FieldType`
constants: v1.15.0 inserted `TimeFullType` at position 17 of the
`iota` list, so every constant after it moved up by one (`Uint64Type` 17
to 18, up to `SkipType` 26 to 27). That is 11 incompatible changes, the
same number the history response gives for the pair, which the test
checks.

**When there is nothing to show.** Three cases are told apart, each from a
saved response: the server is not running (the request fails before any
answer, the panel says how to start it), the module is not in the sample
(every prefix got 404), and the module is in the sample with no pair
analysed (the timeline is drawn with empty dots and the panel names the
`history` command that fills them in). An answer that comes back after the
reader switched tabs or picked another release is dropped, so the panel
never shows one module's symbols under another's name.

**What it does not do.** It shows `/history`, which covers consecutive
pairs of sampled modules only; a module outside the sample with stored
pairs (`/history/stored`) gets the "not in the sample" message. It does
not show `impact`, which needs a project folder on disk.

## 15. How the README images are made

Both images at the top of the README come from one script,
`scripts/readme_images.sh`, so they can be made again and checked. Nothing
in them is typed in by hand.

**The side panel screenshot.** The script builds the binary, starts
`semver-drift serve -cache .cache` (the store the study left) and starts
Google Chrome headless with the DevTools protocol open on a local port.
Two things stand in the way of "just load the extension":

1. Google Chrome (not Chromium) has dropped the `--load-extension` flag;
   Chrome 158 here started without the extension when given it. So the
   script asks Chrome over the protocol instead
   (`Extensions.loadUnpacked`, allowed when Chrome is started with
   `--enable-unsafe-extension-debugging`). This loads `extension/`
   exactly like "Load unpacked" in `chrome://extensions`.
2. `chrome.sidePanel.open()` only works inside a user gesture, like the
   click on the toolbar button. Calling it from the protocol is refused
   ("may only be called in response to a user gesture"), even with the
   protocol's own `userGesture` option. So the script opens a helper tab
   from the extension, sends it a real mouse click (`Input.dispatchMouseEvent`),
   and the click handler opens the panel. Then the helper tab is closed,
   the pkg.go.dev tab is active again, and the panel follows it the same
   way it does for a user (section 14).

Headless Chrome does not draw its own window frame, so the script takes
two pictures, the page (1000 x 640) and the panel (420 x 640), and puts
them side by side with a one pixel border, the way Chrome lays out a side
panel. The script prints what the panel said, which is where the numbers
under the image come from: on 2026-12-10 for zap it picked v1.15.0 and
said "36 releases: 2 breaking, 15 compatible, 0 unknown, 18 not analysed"
and "0 removed, 11 changed (11 incompatible), 9 added", the same pair
checked by hand in section 14.

**The terminal GIF.** The script copies cobra v1.9.1 out of the module
cache into a temp folder and runs four commands there, saving each output
exactly: `go build` (it builds), `semver-drift impact` for pflag v1.0.8,
`go get` of that version and `go build` again. The environment is the one
`cmd/warnings` uses (cgo off, linux/amd64, no toolchain switching), so this
is the cobra case of section 11 replayed. The only edit to the output is
the temp folder path, replaced by `.`.

A GIF is a list of pictures, each with a time to stay on screen. The
frames are planned in `scripts/capture/frames.mjs`: each command appears
3 characters at a time (50 ms a frame), waits 0.5 s, then its whole output
appears and stays 2.2 s; the last frame stays 5 s before the loop. Every
frame is drawn at the size of the biggest one, so the picture does not
jump. Chrome draws each frame as a small HTML page, and ffmpeg joins the
PNGs into a GIF with a 32 colour palette. The planning has `node:test`
tests with the frame lists written out by hand (for an 8 character command:
"go ", "go bui", "go build", then the output), and the HTML escaping is
tested on a Go error with `<` in it.

**What to read from it.** `impact` printed `command.go:42:30`,
`command.go:1875:12` and `command.go:1875:40`; `go build` rejected exactly
those three positions. One case, picked because it is a real break with a
clean answer; the full counts, including the over-warnings, are in
sections 11 and 12.

## 16. How the packages fit together

The README diagram shows every package in `internal/`. Read it as five
groups, each one step further from the raw data.

| Group | Packages | What goes in | What comes out |
|---|---|---|---|
| one release pair | `proxy`, `sumcheck`, `fetch`, `surface`, `drift`, `versions`, `analyze`, `store` | a module and two versions | one report: verdict, step, list of changes |
| your project | `usage`, `impact` | a project folder and a proposed upgrade | the lines that use a changed symbol |
| measurements | `sample`, `history`, `study`, `agree`, `warnings`, `eval`, `bench`, `watch` | the sample, hand labels, pinned projects, the index feed | the tables in `data/results/` and `docs/results/`, the new pairs since a date |
| output and serving | `report`, `server` | reports from the groups above | text, JSON, the local API |
| offline tests | `testproxy` | fixture folders | a fake module proxy and checksum database |

The order inside the first group is the order of the work for one pair:
`proxy` downloads the two zips, `sumcheck` checks each against
sum.golang.org (section 3), `fetch` unpacks them, `surface` type-checks
them, `drift` runs apidiff and sorts each change, and `versions` labels
the step (patch, minor, v0). `analyze` is the one function that does all
of this, reading `store` first so the same pair is never done twice
(section 5). Everything else calls `analyze` instead of the steps.

Each measurement command reuses the groups before it, which is why the
numbers can be compared:

- `cmd/study` runs `history` (every pair of one module) over all sample
  modules and counts verdicts (sections 6 and 7).
- `cmd/agree` reads the study's output and the hand labels (section 10).
- `cmd/warnings` and `cmd/eval` run `usage` and `impact` on real projects,
  then `go build`, and score the two against each other (sections 11 and
  12). `eval` borrows the build and error parsing from `warnings` and the
  interval from `study`.

`testproxy` never touches the network: it serves the hand-written fixture
modules over `httptest`, so the tests and `cmd/bench` run the same
download, check, unpack, load and diff path as a real run.

A test in `cmd/semver-drift` (`TestReadmeArchitectureListsEveryInternalPackage`)
fails when a folder in `internal/` has no node in the diagram or no row in
the README table, so the picture cannot fall behind the code.

## 17. Matching, precision and recall on real cases

Sections 8 and 12 give the rules. This section runs them by hand on real
upgrades from `data/results/eval.json` (the run of 2026-12-10), so each
number can be traced to a line of code someone wrote.

**One upgrade, start to end.** caddy v2.8.4 requires
`github.com/google/cel-go` v0.20.1. `go get cel-go@v0.31.0` (v0.32.0 was
refused, its `go.mod` renames the module to `cel.dev/cel-go`) moved 23
modules. Seven of the moved modules are ones caddy's own code references,
so seven diffs were made. The cel-go one:

- `usage` found 466 references from caddy into cel-go.
- The diff v0.20.1 -> v0.31.0 has 77 incompatible changes.
- The join (section 8) kept 7 of them, on 13 statements of caddy. A raw
  diff would warn about all 77 (88 with the other moved modules).

Four of the 13 statements, with the change record from the report store:

| caddy line | change apidiff reports | rule that hit | after `go build` |
|---|---|---|---|
| `celmatcher.go:481-492`, `return interpreter.NewCall(` | `NewCall` parameter `[]Interpretable` became `[]InterpretableV2` | same symbol | error at 483:4, `cannot use []interpreter.Interpretable{…} ... as []interpreter.InterpretableV2 value` |
| `celmatcher.go:386`, `parser.NewGlobalMacro(macroName, 1, ...)` | `NewGlobalMacro` gained a last parameter `...MacroOpt` | same symbol | compiles |
| `celmatcher.go:73`, the struct field `prg cel.Program` | interface `cel.Program` gained method `ConcurrentEval` | interface gained a method | compiles |
| `celmatcher.go:457`, `.Args()` on an `InterpretableCall` | `InterpretableCall.Args` changed signature | same symbol | compiles |

Why the three wrong ones are wrong:

- `NewGlobalMacro` gained a *variadic* parameter (`...` means "zero or
  more"). Every existing call still compiles because it passes zero of
  them. apidiff counts it as incompatible because code that stores the
  function in a variable of the old exact type would break, which caddy
  does not do.
- `cel.Program` is an interface. A new method breaks types that
  *implement* it, but caddy only holds a `Program` that cel-go built for
  it. This is the interface rule guessing wrong, as section 9 warns.
- `Args` returns `[]InterpretableV2` now instead of `[]Interpretable`.
  caddy writes `callArgs := call.Args()` and then type-asserts
  `callArgs[0]` to another interface, which works the same on the new
  element type.

Note the statement rule at work in the first row: `impact` names line 481,
where the call starts, and the compiler points at line 483, where the
argument is. The statement covers lines 481 to 492, so 483 counts as hit.
An exact-line rule would have scored this as one false positive and one
false negative.

**The biggest source of false positives.** grpc-gateway v2.20.0, upgrade
to `google.golang.org/protobuf` v1.36.12. The only hit change is
`protoimpl.MaxVersion`, "value changed from 34 to 36". Every generated
`.pb.go` file contains

    _ = protoimpl.EnforceVersion(protoimpl.MaxVersion - 20)

`EnforceVersion` is an unsigned integer type, so this line fails only if
`MaxVersion` drops below 20, a check protobuf put there on purpose. apidiff
treats every change of a constant's value as incompatible, so each `.pb.go`
file becomes a reported line. Of the 79 false positive lines in the
per-line table, 58 are this one constant.

**The two tables, filled in.** Section 12 defines the cells. With the real
counts:

| per upgrade (88 measured) | build fails | builds |
|---|---:|---:|
| `impact` warns | TP 5 | FP 6 |
| `impact` silent | FN 0 | TN 77 |

- precision = TP / (TP + FP) = 5 / (5 + 6) = 5/11 = 45.5%. When `impact`
  says an upgrade breaks you, it was right a bit under half the time.
- recall = TP / (TP + FN) = 5 / (5 + 0) = 100%. Every upgrade that broke a
  build was warned about.
- The same five upgrades with a raw diff instead: TP 5, FP 38, so
  precision 5/43 = 11.6% at the same recall. Matching removed 32 false
  alarms and no true one.

The five upgrades that broke are caddy with cel-go (above), and
alertmanager and node_exporter each with `prometheus/client_golang` and
with `prometheus/common` (both moves pull `prometheus/common` v0.66.1,
which no longer has the `promlog` package these projects import).

| per line (84 upgrades whose build type-checked) | compiler error | compiles |
|---|---:|---:|
| reported | TP 1 | FP 79 |
| not reported | FN 0 | (not counted) |

precision 1/80 = 1.2%, recall 1/1. Per line there is no true negative
cell, because "every line nobody reported that still compiles" is almost
every line of the project; it would make accuracy look near perfect and
mean nothing. The four `promlog` builds are left out here: the go command
stopped at the missing import before type-checking, so their 118 reported
lines were never compiled (section 12).

**How sure can we be? The Wilson interval.** 5 out of 11 is a small
sample, so 45.5% is a rough estimate. A 95% Wilson interval gives the
range of true rates that fit the data. With k successes out of n, p = k/n
and z = 1.96:

    centre     = (p + z^2/(2n)) / (1 + z^2/n)
    half-width = z / (1 + z^2/n) * sqrt(p(1-p)/n + z^2/(4n^2))

For precision 5/11: p = 0.454545, z^2/n = 3.8416/11 = 0.349236, so the
divisor is 1.349236 and the centre is (0.454545 + 0.174618) / 1.349236 =
0.466313. Under the root, 0.247934/11 + 3.8416/484 = 0.022539 + 0.007937
= 0.030476, root 0.174575; times 1.96/1.349236 = 1.452674 gives a
half-width of 0.253600. The interval is 0.2127 to 0.7199, the 21.3%-72.0%
in `data/results/eval.md`. Unlike the plain p ± z·sqrt(p(1-p)/n), it
stays inside 0 to 1 and does not shrink to nothing at 0 or n successes:
recall 5/5 gives 56.6%-100%, so a true recall of 60% is still consistent
with what was seen. `TestWilson` in `internal/study` checks these two
cases and 1/80 (0.2%-6.7%) against the hand arithmetic.

**The same interval in the study.** The study table
(`data/results/study.md`, made by `cmd/study`) uses it for the share of breaking pairs. For
v1+ patch releases: 179 breaking and 240 compatible, so 179/419 = 42.7%
(38.1%-47.5%). The 285 unknown pairs are not in that fraction, so the
table also shows the two extremes: if all were compatible, 179/704 =
25.4%; if all were breaking, (179 + 285)/704 = 65.9%.

## 18. How long one pair takes: median and p90 over a drawn sample

The first benchmark timed six pairs picked by hand (cobra, four testify
releases, yaml.v3). Those are small, popular modules, so they say little
about a typical pair. `cmd/bench -sample` instead draws pairs from all
2369 consecutive pairs in `data/sample/releases.json`.

**The draw.** Every pair gets a number: the first 8 bytes of
`sha256(seed + " " + module@old..new)`. Pairs are sorted by that number and
the first n are taken. This is the same trick as the hand-label draw in
section 10: nobody chooses the pairs, the same seed always gives the same
pairs, and asking for 30 instead of 20 keeps the first 20. Every pair has
the same chance, so the draw follows the sample's mix: with seed
`issue-15`, 30 pairs gave 14 v0, 10 patch and 6 minor, against an
expected 13.7, 8.9 and 7.4 from the sample's 1084, 704 and 581.

**What is timed.** `analyze.Diff` already records three stages:

- fetch: download the zip (or find it on disk), check its hash, unzip it
  (or find the finished folder)
- load: type-check every package with `go/packages`, which may also
  download the release's own dependencies into the Go module cache
- diff: apidiff and the sorting of changes

Cold is the first call for a pair, with an empty cache. Cached is the
same pair again three times with a new analyzer, so the zip and folder
are reused but the type-check runs again; each stage takes its own median
over those three.

**Why median and p90, not the mean.** Run 1 had three pairs over 13 s
(runc, prometheus/common v0.59.0 and cadvisor v0.19.4 at 18.6 s), most likely because
their dependencies were being downloaded. They pull the mean cold total up
to 4.9 s, while the median was 3.4 s. The median is the
middle pair, so a few slow pairs move it very little. p90 says how bad the
slow end is: 9 in 10 pairs finish by then.

**Worked by hand, run 2, cold total.** The 30 times sorted, smallest
first, start 169, 271, 429 ms (otelrestful twice, etcd client/pkg) and end
2156, 2470, 2596, 2871 ms (x/net, grpc v1.40.1, then the two cadvisor
pairs).

- median: 30 is even, so take the mean of the 15th and 16th values,
  cel-go v0.23.2 at 1200 ms and grpc v1.12.1 at 1239 ms: (1200 + 1239) / 2
  = 1219.5, printed as 1220
- p90, nearest rank: the rank is ceil(0.9 x 30) = 27, and the 27th value is
  x/net at 2156 ms. Exactly 27 of 30 pairs (90%) took 2156 ms or less

Nearest rank always returns a time that was really measured, never a
value between two pairs. With 5 values it gives the largest
(ceil(4.5) = 5), and with 11 values the 10th; both cases are in
`internal/bench/bench_test.go`.

**What the numbers show.** Between run 1 and run 2 only cold load changed
much (median 2930 to 833 ms), so the first-run cost is dependency
downloads, not this tool. Once those are local, type-checking is nearly
all of the time (cached load median 741 ms of 765 ms total) and apidiff
takes under 0.2 ms at the median. Making a study faster therefore means
type-checking less (for example, only the packages that changed), not a
faster diff.

## 19. Keeping the sample current: reading the module index

The sample in `data/sample/releases.json` is a snapshot from 2026-12-08.
Modules keep releasing, and rebuilding the sample means asking the proxy
and deps.dev about all 76 modules again. `semver-drift watch` instead
reads what changed.

**The feed.** index.golang.org lists every version the module proxy has
seen, oldest first, one JSON line each:

```
{"Path":"golang.org/x/net","Version":"v0.64.0","Timestamp":"2026-12-08T22:16:44.277975Z"}
```

`?since=T&limit=N` returns the first N lines with a timestamp at or after
T (at most 2000). The timestamp is when the proxy first saw the version,
not when the tag was made; a release nobody has asked the proxy for is
not in the feed yet.

**Paging.** Ask for a page, take the timestamp of its last line, and ask
again from there. Because `since` includes T itself, the next page starts
with the lines at T that were already read. `watch` remembers the
path@version lines at the last timestamp of each page (the "edge") and
skips them when they come back. A page shorter than the limit means the
end of the feed.

One case cannot be paged: if a full page has the same timestamp from top
to bottom, asking again from that timestamp returns the same page. `watch`
stops with an error that says to raise `-limit` instead of looping.

**Checked by hand.** In the real run, 25 pages of 2000 lines are 50,000
lines, and the progress line says 49,976 versions. Page 1 has no edge to
skip, so the 24 pages after it skipped 50,000 - 49,976 = 24 lines that
had already been read at the end of the page before. The tests in
`internal/watch/watch_test.go` do the same on a seven-line feed with
`limit 3`: the server is asked for `since` = :00, :02, :03, :04, :05,
five pages, and all seven lines come out once. With `limit 2` the second
page is two lines both at :02, which is the stuck case, and the test
expects the error.

**From versions to pairs.** For each sampled module the new versions go
through the same filter as `history`: no pre-releases, no
pseudo-versions, no `+incompatible`, only the major the path allows
(`/v2` takes only v2.x.y). The new ones are merged with the known
releases, sorted, and made into consecutive pairs. A pair that was not
in the sample's own pair list is new; a sample pair that is no longer
consecutive was split.

Worked by hand on the real grpc case: the sample ends v1.84.0, v1.85.0,
so its last pair is v1.84.0..v1.85.0. The feed brings v1.84.1 and
v1.85.1. Sorted: v1.84.0, v1.84.1, v1.85.0, v1.85.1, so the pairs are
v1.84.0..v1.84.1 (patch), v1.84.1..v1.85.0 (minor) and v1.85.0..v1.85.1
(patch), all three new, and v1.84.0..v1.85.0 is reported as split. The
step labels are the ones from section 1: same major and minor is patch,
same major is minor, a v0 start is v0.

**What it cannot see.** Retractions are in a module's go.mod, not in the
feed, so a release retracted after publishing is still listed. A
module's first release has nothing before it and is listed without a
pair. And the feed covers every Go module (about 3,900 versions an hour
in this run), so going back a week means reading about 330 pages to find
a dozen releases.


## 20. Releasing a version

A release is a git tag like `v1.0.0`. Pushing it starts
`.github/workflows/release.yml`, which runs `go run ./cmd/release -tag
v1.0.0 -out dist`. Before building anything, `cmd/release` checks three
things agree: the tag without its `v`, the first dated `## [x.y.z]`
heading in CHANGELOG.md, and `version` in `extension/manifest.json`. A
fourth, the `version` constant the binary prints, is held to the
changelog by a Go test, and the workflow runs the built linux binary and
compares its output with the tag. If any of them differ, nothing is
released.

**What 1.0.0 means here.** Semantic versioning is a promise about a
public API, which is what this project measures for Go modules. For
semver-drift the public API is the command line (commands, flags, exit
codes, `-json` output) and the local HTTP API under `/api/v1`. All Go
packages sit under `internal/`, which the Go toolchain does not let other
modules import, so there is no Go API to keep stable.

**The files.** Go cross-compiles without a C toolchain when cgo is off,
so one Linux runner builds all three binaries by setting `GOOS` and
`GOARCH`: linux/amd64, darwin/arm64 (Apple silicon) and windows/amd64.
Each goes into an archive with LICENSE, README.md and CHANGELOG.md. The
extension zip holds only what Chrome loads, `manifest.json` and `src/`.
Every archive entry gets the release date as its time, so building twice
from the same commit gives the same files: two local runs of v1.0.0 gave
identical `SHA256SUMS`. `SHA256SUMS` uses the format `sha256sum -c`
reads, and the release text is the CHANGELOG section of the version.

**Checked by hand.** `TestChecksums` hashes the three bytes `abc` and
expects `ba7816bf...f20015ad`, the published SHA-256 test vector, so the
hash and the line format are right before any archive is hashed.
