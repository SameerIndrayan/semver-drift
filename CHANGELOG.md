# Changelog

## [Unreleased]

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
- Release lists and pairs are now built per module path: tags from another
  major (a v4 tag under a `/v5` path, v3 under `gopkg.in/yaml.v2`) and
  `+incompatible` tags under a `/vN` path are never counted as releases.
