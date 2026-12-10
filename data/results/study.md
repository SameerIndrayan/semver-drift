| pairs | modules | pairs analysed | compatible | breaking | unknown | breaking share (95% CI) | if unknowns were compatible / breaking | modules with a breaking pair |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| v1+ patch | 37 | 704 | 240 | 179 | 285 | 42.7% (38.1%-47.5%) | 25.4% / 65.9% | 18 |
| v1+ minor | 37 | 581 | 94 | 182 | 305 | 65.9% (60.2%-71.3%) | 31.3% / 83.8% | 17 |
| v1+ patch and minor | 41 | 1285 | 334 | 361 | 590 | 51.9% (48.2%-55.6%) | 28.1% / 74.0% | 21 |
| v0 (no promise) | 34 | 1084 | 457 | 155 | 472 | 25.3% (22.0%-28.9%) | 14.3% / 57.8% | 23 |

Unknown pairs: 1062 (needs newer go 519, type-check 269, other platform 140, dependencies 103, no packages 15, download 10, checksum 4, other 2).
Sample: 76 modules; 64 with at least one studied pair; 12 skipped (no tagged release 8, one tagged release, no pair 4); 0 pairs of other steps skipped.

Modules with the most breaking v1+ patch and minor pairs:

| module | patch and minor pairs | breaking | unknown |
|---|---:|---:|---:|
| google.golang.org/grpc | 188 | 133 | 55 |
| github.com/onsi/ginkgo/v2 | 85 | 72 | 13 |
| github.com/onsi/gomega | 85 | 70 | 15 |
| google.golang.org/protobuf | 36 | 18 | 0 |
| github.com/prometheus/client_golang | 44 | 13 | 3 |
| github.com/golang/protobuf | 17 | 9 | 3 |
| github.com/stretchr/testify | 30 | 8 | 8 |
| github.com/emicklei/go-restful/v3 | 30 | 6 | 8 |
| go.opentelemetry.io/proto/otlp | 13 | 5 | 3 |
| github.com/gogo/protobuf | 7 | 4 | 0 |
