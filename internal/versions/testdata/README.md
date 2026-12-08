# Real proxy responses for the versions tests

Every file under `proxy/` is a response from https://proxy.golang.org,
copied byte for byte from the tool's own download cache (`.cache/dl/proxy`)
after `go run ./cmd/fetchdata -out data/sample` on 2026-12-08 (UTC), the
retrieval date of the committed sample. The layout follows the proxy
protocol: `<escaped module path>/@v/list` and `<escaped module path>/@v/<version>.mod`.

| Module | Why it is here |
|---|---|
| github.com/prometheus/common | 36 retracted versions, including every v1.x tag and the self-retracting v1.20.99 |
| github.com/fsnotify/fsnotify | two retractions in the middle of v1 (v1.5.0, v1.5.3) |
| github.com/robfig/cron/v3 | `/v3` path with a pre-release tag |
| gopkg.in/yaml.v2 | gopkg.in `.v2` path |
| github.com/libopenstorage/openstorage | 61 `+incompatible` tags next to one v1 tag |
| github.com/coreos/go-oidc | only `+incompatible` tags |
| github.com/go-logr/logr | `-rc1` pre-releases between releases |
| github.com/armon/circbuf | no tags at all (empty list) |

The expected release lists in `reallists_test.go` were written out by hand
from these files. The `.mod` files are the go.mod of the highest version in
each list, which is where the go command reads retractions from.
