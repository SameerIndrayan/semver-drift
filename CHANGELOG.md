# Changelog

## [Unreleased]

- Release lists and pairs are now built per module path: tags from another
  major (a v4 tag under a `/v5` path, v3 under `gopkg.in/yaml.v2`) and
  `+incompatible` tags under a `/vN` path are never counted as releases.
