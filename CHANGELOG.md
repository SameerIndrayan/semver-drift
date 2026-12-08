# Changelog

## [Unreleased]

- `diff` and `serve` verify every downloaded zip against the Go checksum
  database (sum.golang.org by default, `-sumdb` or `GOSUMDB` to change it,
  `off` to disable; `GONOSUMDB`/`GOPRIVATE` modules are skipped). A hash
  mismatch or an unreachable database makes the pair `unknown` (exit 3)
  with the reason in the report.
- Release lists and pairs are now built per module path: tags from another
  major (a v4 tag under a `/v5` path, v3 under `gopkg.in/yaml.v2`) and
  `+incompatible` tags under a `/vN` path are never counted as releases.
