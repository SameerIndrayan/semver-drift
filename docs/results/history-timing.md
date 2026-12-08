# history: wall time of a full module record by job count

`semver-drift history -jobs N -cache <new empty dir> github.com/spf13/cobra`,
run on 2026-12-08 on an Apple M3 Ultra (28 cores), macOS, Go 1.23.4.
Every run started with an empty semver-drift cache and report store, so it
downloaded, verified, extracted, type-checked and compared all 27 releases
(26 pairs). The shared Go module cache already held cobra's dependencies
after the first run. Times are `real` from `/usr/bin/time -p`.

| run | jobs | real (s) | note |
|---:|---:|---:|---|
| 1 | 4 | 20.35 | first run; Go module cache still being filled |
| 2 | 1 | 21.04 | |
| 3 | 4 | 11.46 | |
| 4 | 1 | 21.44 | |
| 5 | 4 | 11.22 | |
| 6 | 8 | 11.31 | |

All runs printed the same timeline (exit 1: breaking pairs present), saved
in `history-cobra.txt` (text) and `history-cobra.json` (JSON, printed by a
later run from the report store, hence `"from_store": true`).

With the Go module cache warm, 4 jobs took about 11.3 s against about
21.2 s for 1 job; 8 jobs gave nothing more. A rerun against a filled
report store reads every pair from disk instead (gopkg.in/yaml.v3: 0.007 s
for the second run). Two or three runs per setting: these are rough
numbers, not a benchmark.
