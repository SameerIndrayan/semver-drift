# Roadmap

The foundation (this first stage) is on `main`: release metadata from the
proxy and deps.dev with a committed sample, safe download and extraction,
type-checked API loading, apidiff classification, the `diff` and `serve`
commands, a loopback HTTP API with an OpenAPI description, the extension's
logic with `node:test`, an offline and a real benchmark, and CI on push and
pull request.

Next stages, one pull request each, roughly in this order:

1. Version edge cases (done): release lists are built per module path
   (`/vN`, gopkg.in `.vN`), with hand-checked tests on eight real proxy
   lists covering retractions, `+incompatible`, pre-releases and
   pseudo-versions.
2. Proxy hardening (done): every zip is verified against the checksum
   database (sum.golang.org, or `GOSUMDB`) before extraction; a mismatch or
   an unreachable database makes the pair unknown.
3. Persistent result store (done): each compatible or breaking report is
   one JSON file keyed `module@old..new`, read by the CLI, the server and
   the analyzer before analysing; damaged files are analysed again.
4. `history` command (done): every consecutive pair of one module with a
   job limit, a text timeline and JSON; hand-worked three-release fixture;
   run on gopkg.in/yaml.v3 and github.com/spf13/cobra.
5. The study (done): `cmd/study` runs every v1+ patch, v1+ minor and v0
   pair of the sample and writes `data/results/study.json` and the
   findings table in the README, with module, pair and unknown counts and
   the unknowns by reason. Open follow-ups from its unknowns: load
   Windows-only modules with `GOOS=windows`, and resolve the dependencies
   of releases without a `go.mod` as of their release date instead of
   today.
6. Hand labels (done): 40 v1+ patch and minor pairs drawn by seed from the
   study, labelled in `data/labels.csv` with a note each; `cmd/agree`
   writes the agreement, Cohen's kappa and every disagreement.
7. `usage` (done): every dependency symbol a project references, with file,
   line and column; promoted fields and methods, method values, generic
   instances and aliases resolved to the defining symbol, checked on a
   hand-worked fixture; `semver-drift usage [dir]`.
8. `impact` (done): intersect usage with a proposed upgrade's incompatible
   changes (same symbol, member of a changed type, removed package,
   interface that gained a method); text, JSON, exit 1 on a hit; checked
   on a fixture against the real `go build` errors.
9. Warning reduction (done): `cmd/warnings` takes the dependency bumps the
   sample modules made between their newest releases, applies each one
   alone, runs `go build` before and after, and counts raw diff warnings
   against usage-matched ones and the compiler errors matching misses
   (196 upgrades, 130 measured, 801 raw changes against 14 matched).
10. Evaluation (done): `cmd/eval` applies 93 `go get` upgrades to 17
    pinned open-source projects in temp copies, builds before and after,
    and scores `impact` per upgrade (precision 5/11, recall 5/5) and per
    line (1/80), with every wrong case in the README. Open follow-up:
    report the import line when a used package is removed.
11. Extension side panel (done) with the per-release symbol list grouped
    by package, opened from the toolbar next to pkg.go.dev. The README
    shows it on zap's pkg.go.dev page, and a GIF of `impact` next to
    `go build` on cobra, both made by `scripts/readme_images.sh`.
12. Docs: architecture diagram refresh (done: every `internal/` package
    is in the README diagram and table, checked by a test, and
    HOW_IT_WORKS sections 16 and 17 walk the packages and the real eval
    cases; CI badge and a CHANGELOG with a 0.1.0 heading done; "What I
    learned" and "Next steps" in the README, every number checked by a
    test against the Results section, done); v1.0.0 release (done:
    `cmd/release` and `release.yml` build the three binaries and the
    extension zip on a tag, refused if the CHANGELOG entry does not match).
13. Sampled benchmark (done): `cmd/bench -sample` draws 30 pairs by seed
    from `data/sample` and reports median and p90 of fetch, load and diff,
    cold and cached; the fixture run stays in CI.
14. Watch the module index (done): `semver-drift watch -since` pages
    index.golang.org, keeps the sampled modules and prints the release
    pairs the sample does not have yet, including pairs a back port
    splits; paging tested on an `httptest` index.
