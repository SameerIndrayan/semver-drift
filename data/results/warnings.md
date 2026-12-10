Upgrades: 196 from 80 consumer release steps (newest 2 per consumer, go 1.23.4); measured 130 in 35 consumers.
Not measured: baseline-fails 60, unknown-diff 6.
- baseline-fails: go.mod replaces a module with a directory outside the zip: 49
- baseline-fails: a package builds only with cgo or on another platform: 11
- unknown-diff: a release does not type-check: 5
- unknown-diff: no importable packages: 1

| warnings | raw diff | usage matched |
|---|---:|---:|
| incompatible changes reported | 801 | 14 |
| upgrades with a warning | 53 | 9 |

Reduction in reported changes: 98.3% (1 - 14/801).

| real breaks (go build after the upgrade) | count |
|---|---:|
| upgrades whose own code stopped compiling | 2 |
| of those, warned by usage matching | 2 |
| of those, missed by usage matching | 0 |
| of those, warned by the raw diff | 2 |
| upgrades that failed only inside another module | 2 |
| upgrades whose build failed anywhere | 4 |
| of those, missed by usage matching | 2 |
| upgrades warned by usage matching that still compiled | 7 |
| error lines in the consumers' code | 3 |
| of those, on a line usage matching reported | 3 |
| of those, missed | 0 |

Measured upgrades with a raw warning or a failed build:

| consumer | dependency | step | raw | matched | hit lines | error lines | missed lines | errors elsewhere |
|---|---|---|---:|---:|---:|---:|---:|---:|
| github.com/Microsoft/go-winio v0.6.1 | golang.org/x/sys v0.5.0..v0.10.0 | v0 | 20 | 0 | 0 | 0 | 0 | 0 |
| github.com/Microsoft/go-winio v0.6.1 | golang.org/x/tools v0.6.0..v0.11.0 | v0 | 24 | 0 | 0 | 0 | 0 | 0 |
| github.com/Microsoft/go-winio v0.6.2 | github.com/sirupsen/logrus v1.9.3..v1.10.2 | minor | 1 | 0 | 0 | 0 | 0 | 0 |
| github.com/Microsoft/hcsshim v0.13.0 | github.com/containerd/containerd/api v1.7.19..v1.9.0 | minor | 18 | 0 | 0 | 0 | 0 | 0 |
| github.com/Microsoft/hcsshim v0.13.0 | github.com/containerd/go-runc v1.0.0..v1.1.0 | minor | 6 | 0 | 0 | 0 | 0 | 0 |
| github.com/Microsoft/hcsshim v0.13.0 | github.com/opencontainers/runtime-spec v1.2.0..v1.2.1 | patch | 4 | 0 | 0 | 0 | 0 | 0 |
| github.com/Microsoft/hcsshim v0.13.0 | go.etcd.io/bbolt v1.3.10..v1.4.0 | minor | 10 | 0 | 0 | 0 | 0 | 0 |
| github.com/Microsoft/hcsshim v0.13.0 | golang.org/x/sys v0.32.0..v0.33.0 | v0 | 1 | 0 | 0 | 0 | 0 | 0 |
| github.com/Microsoft/hcsshim v0.13.0 | google.golang.org/grpc v1.69.0..v1.72.2 | minor | 19 | 0 | 0 | 0 | 0 | 0 |
| github.com/Microsoft/hcsshim v0.13.0 | google.golang.org/protobuf v1.35.2..v1.36.6 | minor | 1 | 1 | 11 | 0 | 0 | 0 |
| github.com/Microsoft/hcsshim v0.14.1 | github.com/opencontainers/runtime-spec v1.2.1..v1.3.0 | minor | 6 | 0 | 0 | 0 | 0 | 2 |
| github.com/Microsoft/hcsshim v0.14.1 | github.com/sirupsen/logrus v1.9.3..v1.10.2 | minor | 1 | 0 | 0 | 0 | 0 | 0 |
| github.com/container-storage-interface/spec v1.12.0 | google.golang.org/protobuf v1.33.0..v1.36.10 | minor | 10 | 2 | 9 | 0 | 0 | 0 |
| github.com/container-storage-interface/spec v1.9.0 | google.golang.org/grpc v1.57.0..v1.57.1 | patch | 1 | 0 | 0 | 0 | 0 | 0 |
| github.com/container-storage-interface/spec v1.9.0 | google.golang.org/protobuf v1.31.0..v1.33.0 | minor | 11 | 0 | 0 | 0 | 0 | 1 |
| github.com/containerd/cgroups v1.0.4 | github.com/cilium/ebpf v0.4.0..v0.9.1 | v0 | 43 | 0 | 0 | 0 | 0 | 0 |
| github.com/coredns/corefile-migration v1.0.21 | github.com/spf13/cobra v1.1.3..v1.8.0 | minor | 2 | 0 | 0 | 0 | 0 | 0 |
| github.com/coreos/go-systemd/v22 v22.3.0 | github.com/godbus/dbus/v5 v5.0.3..v5.0.4 | patch | 1 | 1 | 6 | 0 | 0 | 0 |
| github.com/cyphar/filepath-securejoin v0.5.2 | github.com/stretchr/testify v1.7.1..v1.11.1 | minor | 2 | 0 | 0 | 0 | 0 | 0 |
| github.com/cyphar/filepath-securejoin v0.5.2 | golang.org/x/sys v0.18.0..v0.26.0 | v0 | 18 | 0 | 0 | 0 | 0 | 0 |
| github.com/fsnotify/fsnotify v1.7.0 | golang.org/x/sys v0.4.0..v0.13.0 | v0 | 35 | 0 | 0 | 0 | 0 | 0 |
| github.com/golang/protobuf v1.5.3 | google.golang.org/protobuf v1.26.0..v1.33.0 | minor | 19 | 3 | 2 | 1 | 0 | 0 |
| github.com/google/cadvisor v0.54.1 | github.com/docker/go-connections v0.5.0..v0.6.0 | v0 | 2 | 0 | 0 | 0 | 0 | 0 |
| github.com/google/cadvisor v0.54.1 | github.com/opencontainers/cgroups v0.0.4..v0.0.6 | v0 | 3 | 1 | 4 | 0 | 0 | 0 |
| github.com/google/cadvisor v0.55.1 | github.com/opencontainers/runtime-spec v1.2.1..v1.3.0 | minor | 6 | 0 | 0 | 0 | 0 | 0 |
| github.com/google/cadvisor v0.55.1 | github.com/stretchr/testify v1.10.0..v1.11.1 | minor | 1 | 0 | 0 | 0 | 0 | 0 |
| github.com/google/cel-go v0.25.0 | cel.dev/expr v0.23.1..v0.24.0 | v0 | 2 | 0 | 0 | 0 | 0 | 0 |
| github.com/google/cel-go v0.26.1 | cel.dev/expr v0.24.0..v0.25.1 | v0 | 8 | 0 | 0 | 0 | 0 | 0 |
| github.com/google/cel-go v0.26.1 | google.golang.org/protobuf v1.34.2..v1.36.10 | minor | 4 | 1 | 4 | 0 | 0 | 0 |
| github.com/google/gnostic-models v0.6.8 | google.golang.org/protobuf v1.27.1..v1.35.1 | minor | 11 | 1 | 4 | 0 | 0 | 0 |
| github.com/onsi/ginkgo/v2 v2.28.0 | github.com/onsi/gomega v1.38.2..v1.39.0 | minor | 3 | 0 | 0 | 0 | 0 | 0 |
| github.com/onsi/gomega v1.38.2 | github.com/onsi/ginkgo/v2 v2.25.1..v2.25.3 | patch | 3 | 0 | 0 | 0 | 0 | 0 |
| github.com/onsi/gomega v1.39.0 | github.com/onsi/ginkgo/v2 v2.25.3..v2.28.0 | minor | 4 | 0 | 0 | 0 | 0 | 0 |
| github.com/opencontainers/selinux v1.12.0 | golang.org/x/sys v0.1.0..v0.26.0 | v0 | 43 | 0 | 0 | 0 | 0 | 0 |
| github.com/prometheus/client_golang v1.23.1 | github.com/prometheus/common v0.66.0..v0.66.1 | v0 | 2 | 0 | 0 | 0 | 0 | 0 |
| github.com/prometheus/client_model v0.6.1 | google.golang.org/protobuf v1.33.0..v1.36.6 | minor | 10 | 2 | 2 | 0 | 0 | 0 |
| github.com/prometheus/common v0.63.0 | golang.org/x/net v0.35.0..v0.40.0 | v0 | 235 | 0 | 0 | 0 | 0 | 0 |
| github.com/prometheus/common v0.65.0 | github.com/stretchr/testify v1.10.0..v1.11.1 | minor | 1 | 0 | 0 | 0 | 0 | 0 |
| github.com/spf13/cobra v1.9.1 | github.com/spf13/pflag v1.0.6..v1.0.8 | patch | 2 | 2 | 2 | 2 | 0 | 0 |
| go.etcd.io/etcd/api/v3 v3.5.12 | github.com/golang/protobuf v1.5.3..v1.5.4 | patch | 2 | 0 | 0 | 0 | 0 | 0 |
| go.etcd.io/etcd/api/v3 v3.5.21 | google.golang.org/grpc v1.59.0..v1.71.1 | minor | 133 | 0 | 0 | 0 | 0 | 0 |
| go.etcd.io/etcd/client/pkg/v3 v3.5.21 | github.com/stretchr/testify v1.9.0..v1.10.0 | minor | 1 | 0 | 0 | 0 | 0 | 0 |
| go.opentelemetry.io/proto/otlp v1.8.0 | google.golang.org/grpc v1.75.0..v1.75.1 | patch | 1 | 0 | 0 | 0 | 0 | 0 |
| go.uber.org/zap v1.24.0 | github.com/benbjohnson/clock v1.1.0..v1.3.0 | minor | 3 | 0 | 0 | 0 | 0 | 0 |
| golang.org/x/crypto v0.40.0 | golang.org/x/sys v0.34.0..v0.35.0 | v0 | 10 | 0 | 0 | 0 | 0 | 0 |
| golang.org/x/net v0.41.0 | golang.org/x/sys v0.33.0..v0.34.0 | v0 | 11 | 0 | 0 | 0 | 0 | 0 |
| golang.org/x/net v0.42.0 | golang.org/x/sys v0.34.0..v0.35.0 | v0 | 10 | 0 | 0 | 0 | 0 | 0 |
| golang.org/x/term v0.32.0 | golang.org/x/sys v0.33.0..v0.34.0 | v0 | 11 | 0 | 0 | 0 | 0 | 0 |
| golang.org/x/term v0.33.0 | golang.org/x/sys v0.34.0..v0.35.0 | v0 | 10 | 0 | 0 | 0 | 0 | 0 |
| golang.org/x/tools v0.34.0 | golang.org/x/sync v0.15.0..v0.16.0 | v0 | 2 | 0 | 0 | 0 | 0 | 0 |
| google.golang.org/grpc v1.75.1 | golang.org/x/sync v0.15.0..v0.16.0 | v0 | 2 | 0 | 0 | 0 | 0 | 0 |
| google.golang.org/grpc v1.75.1 | golang.org/x/sys v0.33.0..v0.34.0 | v0 | 11 | 0 | 0 | 0 | 0 | 0 |
| google.golang.org/protobuf v1.25.0 | github.com/golang/protobuf v1.4.1..v1.5.0 | minor | 1 | 0 | 0 | 0 | 0 | 0 |

Error lines in other modules of the build (usage of the consumer cannot see these):

- github.com/Microsoft/hcsshim v0.14.1, github.com/opencontainers/runtime-spec..v1.3.0: `github.com/containerd/cgroups/v3@v3.0.5/cgroup1/pids.go:50:53` invalid operation: resources.Pids.Limit > 0 (mismatched types *int64 and untyped int)
- github.com/Microsoft/hcsshim v0.14.1, github.com/opencontainers/runtime-spec..v1.3.0: `github.com/containerd/cgroups/v3@v3.0.5/cgroup1/pids.go:53:29` cannot use resources.Pids.Limit (variable of type *int64) as int64 value in argument to strconv.FormatInt
- github.com/container-storage-interface/spec v1.9.0, google.golang.org/protobuf..v1.33.0: `github.com/golang/protobuf@v1.5.3/protoc-gen-go/descriptor/descriptor.pb.go:106:61` undefined: descriptorpb.Default_FileOptions_PhpGenericServices
