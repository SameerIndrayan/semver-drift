Command: `go run ./cmd/bench` (offline fixture pair, also run in CI), 2026-12-10, same machine as bench-sample.md.

| module | pair | step | status | incompatible | cold fetch | cold load | cold diff | cold total | cached fetch | cached load | cached diff | cached total |
|---|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| example.com/shapes | v1.0.0..v1.1.0 | minor | breaking | 5 | 75 | 61 | 0.07 | 136 | 0.60 | 47 | 0.06 | 47 |

pairs: 1 (1 breaking), cached runs per pair: 3, times in ms

| stage | cold median | cold p90 | cached median | cached p90 |
|---|---:|---:|---:|---:|
| fetch | 75 | 75 | 0.60 | 0.60 |
| load | 61 | 61 | 47 | 47 |
| diff | 0.07 | 0.07 | 0.06 | 0.06 |
| total | 136 | 136 | 47 | 47 |
