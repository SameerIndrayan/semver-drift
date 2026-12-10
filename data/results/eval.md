Upgrades: 93 (go 1.23.4, newest of 6 releases go get could apply); measured 88 in 17 consumers.
Not measured: unknown-diff 5.
- unknown-diff: a release does not type-check: 5

Lines (the consumer's own code; reported by impact against a compiler error after the upgrade):

| | compiler error | compiles |
|---|---:|---:|
| reported | 1 | 79 |
| not reported | 0 | - |

- Precision: 1 of 80, 1.2% (95% CI 0.2%-6.7%)
- Recall: 1 of 1, 100.0% (95% CI 20.7%-100.0%)

Left out of the line counts: 4 upgrades whose build stopped at an import it could not resolve, before any type checking (118 reported lines in them were never compiled). They count in the upgrade table.

Upgrades (impact reports at least one line, against go build failing):

| prediction | build fails anywhere | builds | own code fails | own code builds |
|---|---:|---:|---:|---:|
| impact warns | 5 | 6 | 5 | 6 |
| impact silent | 0 | 77 | 0 | 77 |
| raw diff warns | 5 | 38 | | |
| raw diff silent | 0 | 45 | | |

- impact, build fails anywhere: precision 5 of 11, 45.5% (95% CI 21.3%-72.0%), recall 5 of 5, 100.0% (95% CI 56.6%-100.0%)
- impact, own code fails: precision 5 of 11, 45.5% (95% CI 21.3%-72.0%), recall 5 of 5, 100.0% (95% CI 56.6%-100.0%)
- raw diff, build fails anywhere: precision 5 of 43, 11.6% (95% CI 5.1%-24.5%), recall 5 of 5, 100.0% (95% CI 56.6%-100.0%)

Measured upgrades with a raw warning or a failed build:

| consumer | upgrade | raw | matched | reported lines | error lines | tp | fp | fn | errors elsewhere |
|---|---|---:|---:|---:|---:|---:|---:|---:|---:|
| github.com/caddyserver/caddy/v2 v2.8.4 | github.com/google/cel-go v0.20.1..v0.31.0 | 88 | 7 | 13 | 1 | 1 | 12 | 0 | 0 |
| github.com/caddyserver/caddy/v2 v2.8.4 | github.com/prometheus/client_golang v1.19.1..v1.23.2 | 272 | 1 | 3 | 0 | 0 | 3 | 0 | 0 |
| github.com/caddyserver/caddy/v2 v2.8.4 | github.com/spf13/cobra v1.8.0..v1.10.2 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/caddyserver/caddy/v2 v2.8.4 | golang.org/x/crypto v0.23.0..v0.41.0 | 266 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/caddyserver/caddy/v2 v2.8.4 | golang.org/x/net v0.25.0..v0.43.0 | 266 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/caddyserver/caddy/v2 v2.8.4 | golang.org/x/sys v0.20.0..v0.35.0 | 29 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/caddyserver/caddy/v2 v2.8.4 | golang.org/x/term v0.20.0..v0.34.0 | 29 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/go-delve/delve v1.22.1 | github.com/spf13/cobra v1.7.0..v1.10.2 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/go-delve/delve v1.22.1 | golang.org/x/sys v0.13.0..v0.35.0 | 34 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/go-delve/delve v1.22.1 | golang.org/x/tools v0.14.0..v0.36.0 | 42 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/go-task/task/v3 v3.38.0 | github.com/stretchr/testify v1.9.0..v1.12.1 | 10 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/google/go-containerregistry v0.19.2 | github.com/spf13/cobra v1.7.0..v1.10.2 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/google/go-containerregistry v0.19.2 | golang.org/x/tools v0.9.1..v0.36.0 | 10 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/google/ko v0.16.0 | github.com/spf13/cobra v1.8.0..v1.10.2 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/google/ko v0.16.0 | github.com/stretchr/testify v1.9.0..v1.12.1 | 10 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/google/ko v0.16.0 | golang.org/x/tools v0.21.0..v0.36.0 | 7 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0 | google.golang.org/grpc v1.64.0..v1.75.1 | 62 | 2 | 31 | 0 | 0 | 31 | 0 | 0 |
| github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0 | google.golang.org/protobuf v1.34.1..v1.36.12 | 4 | 1 | 29 | 0 | 0 | 29 | 0 | 0 |
| github.com/mikefarah/yq/v4 v4.44.2 | github.com/spf13/cobra v1.8.0..v1.10.2 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/mikefarah/yq/v4 v4.44.2 | golang.org/x/net v0.26.0..v0.43.0 | 236 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/prometheus/alertmanager v0.27.0 | github.com/prometheus/client_golang v1.18.0..v1.23.2 | 260 | 5 | 20 | 2 | 0 | 20 | 2 | 0 |
| github.com/prometheus/alertmanager v0.27.0 | github.com/prometheus/common v0.46.0..v0.66.1 | 260 | 5 | 20 | 2 | 0 | 20 | 2 | 0 |
| github.com/prometheus/alertmanager v0.27.0 | github.com/stretchr/testify v1.8.4..v1.12.1 | 10 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/prometheus/alertmanager v0.27.0 | golang.org/x/net v0.20.0..v0.43.0 | 235 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/prometheus/alertmanager v0.27.0 | golang.org/x/tools v0.17.0..v0.36.0 | 235 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/prometheus/node_exporter v1.8.1 | github.com/godbus/dbus/v5 v5.1.0..v5.2.4 | 19 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/prometheus/node_exporter v1.8.1 | github.com/opencontainers/selinux v1.11.0..v1.15.1 | 34 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/prometheus/node_exporter v1.8.1 | github.com/prometheus/client_golang v1.19.0..v1.23.2 | 85 | 30 | 39 | 2 | 0 | 39 | 2 | 0 |
| github.com/prometheus/node_exporter v1.8.1 | github.com/prometheus/common v0.53.0..v0.66.1 | 84 | 30 | 39 | 2 | 0 | 39 | 2 | 0 |
| github.com/prometheus/node_exporter v1.8.1 | golang.org/x/sys v0.19.0..v0.35.0 | 33 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| github.com/stern/stern v1.30.0 | github.com/spf13/cobra v1.8.0..v1.10.2 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| go.etcd.io/bbolt v1.3.10 | github.com/stretchr/testify v1.8.1..v1.12.1 | 10 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| go.etcd.io/bbolt v1.3.10 | golang.org/x/sys v0.4.0..v0.35.0 | 50 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| helm.sh/helm/v3 v3.15.2 | github.com/spf13/cobra v1.8.0..v1.10.2 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| helm.sh/helm/v3 v3.15.2 | golang.org/x/crypto v0.21.0..v0.41.0 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| k8s.io/kube-state-metrics/v2 v2.12.0 | github.com/prometheus/client_golang v1.19.0..v1.23.2 | 23 | 1 | 1 | 0 | 0 | 1 | 0 | 0 |
| k8s.io/kube-state-metrics/v2 v2.12.0 | github.com/prometheus/common v0.51.1..v0.66.1 | 23 | 1 | 1 | 0 | 0 | 1 | 0 | 0 |
| k8s.io/kube-state-metrics/v2 v2.12.0 | github.com/spf13/cobra v1.8.0..v1.10.2 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| sigs.k8s.io/controller-runtime v0.18.4 | github.com/onsi/ginkgo/v2 v2.17.1..v2.28.0 | 43 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| sigs.k8s.io/controller-runtime v0.18.4 | github.com/onsi/gomega v1.32.0..v1.39.0 | 43 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| sigs.k8s.io/controller-runtime v0.18.4 | github.com/prometheus/client_golang v1.16.0..v1.23.2 | 40 | 1 | 2 | 0 | 0 | 2 | 0 | 0 |
| sigs.k8s.io/controller-runtime v0.18.4 | golang.org/x/sys v0.18.0..v0.35.0 | 33 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |
| sigs.k8s.io/metrics-server v0.7.1 | github.com/spf13/cobra v1.8.0..v1.10.2 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 |

Wrong upgrades (impact warned and the build passed, or it was silent and the build failed):

- warned, builds: github.com/caddyserver/caddy/v2 v2.8.4, github.com/prometheus/client_golang v1.19.1..v1.23.2, 3 lines reported
- warned, builds: github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc v1.64.0..v1.75.1, 31 lines reported
- warned, builds: github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf v1.34.1..v1.36.12, 29 lines reported
- warned, builds: k8s.io/kube-state-metrics/v2 v2.12.0, github.com/prometheus/client_golang v1.19.0..v1.23.2, 1 lines reported
- warned, builds: k8s.io/kube-state-metrics/v2 v2.12.0, github.com/prometheus/common v0.51.1..v0.66.1, 1 lines reported
- warned, builds: sigs.k8s.io/controller-runtime v0.18.4, github.com/prometheus/client_golang v1.16.0..v1.23.2, 2 lines reported

Builds that stopped at an import (not scored per line):

- github.com/prometheus/alertmanager v0.27.0, github.com/prometheus/client_golang..v1.23.2: `cmd/alertmanager/main.go:38:2` cannot find module providing package github.com/prometheus/common/promlog: module lookup disabled by GOPROXY=off (20 lines reported in this upgrade, none compiled)
- github.com/prometheus/alertmanager v0.27.0, github.com/prometheus/client_golang..v1.23.2: `cmd/alertmanager/main.go:39:2` cannot find module providing package github.com/prometheus/common/promlog/flag: module lookup disabled by GOPROXY=off (20 lines reported in this upgrade, none compiled)
- github.com/prometheus/alertmanager v0.27.0, github.com/prometheus/common..v0.66.1: `cmd/alertmanager/main.go:38:2` cannot find module providing package github.com/prometheus/common/promlog: module lookup disabled by GOPROXY=off (20 lines reported in this upgrade, none compiled)
- github.com/prometheus/alertmanager v0.27.0, github.com/prometheus/common..v0.66.1: `cmd/alertmanager/main.go:39:2` cannot find module providing package github.com/prometheus/common/promlog/flag: module lookup disabled by GOPROXY=off (20 lines reported in this upgrade, none compiled)
- github.com/prometheus/node_exporter v1.8.1, github.com/prometheus/client_golang..v1.23.2: `node_exporter.go:26:2` cannot find module providing package github.com/prometheus/common/promlog: module lookup disabled by GOPROXY=off (39 lines reported in this upgrade, none compiled)
- github.com/prometheus/node_exporter v1.8.1, github.com/prometheus/client_golang..v1.23.2: `node_exporter.go:27:2` cannot find module providing package github.com/prometheus/common/promlog/flag: module lookup disabled by GOPROXY=off (39 lines reported in this upgrade, none compiled)
- github.com/prometheus/node_exporter v1.8.1, github.com/prometheus/common..v0.66.1: `node_exporter.go:26:2` cannot find module providing package github.com/prometheus/common/promlog: module lookup disabled by GOPROXY=off (39 lines reported in this upgrade, none compiled)
- github.com/prometheus/node_exporter v1.8.1, github.com/prometheus/common..v0.66.1: `node_exporter.go:27:2` cannot find module providing package github.com/prometheus/common/promlog/flag: module lookup disabled by GOPROXY=off (39 lines reported in this upgrade, none compiled)

Reported lines that broke (true positives):

- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:481` github.com/google/cel-go/interpreter.NewCall: signature-changed

Reported lines that still compile (false positives):

- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:73` github.com/google/cel-go/cel.Program.ConcurrentEval: added
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:384` github.com/google/cel-go/parser.NewGlobalVarArgMacro: signature-changed
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:386` github.com/google/cel-go/parser.NewGlobalMacro: signature-changed
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:388` github.com/google/cel-go/parser.NewGlobalMacro: signature-changed
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:394` github.com/google/cel-go/parser.NewGlobalMacro: signature-changed
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:401` github.com/google/cel-go/parser.NewGlobalMacro: signature-changed
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:457` github.com/google/cel-go/interpreter.InterpretableCall.Args: signature-changed
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:515` github.com/google/cel-go/parser.ExprHelper.AccuIdentName: added; github.com/google/cel-go/parser.ExprHelper.NewComprehensionTwoVar: added
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:536` github.com/google/cel-go/parser.ExprHelper.AccuIdentName: added; github.com/google/cel-go/parser.ExprHelper.NewComprehensionTwoVar: added
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/celmatcher.go:552` github.com/google/cel-go/parser.ExprHelper.AccuIdentName: added; github.com/google/cel-go/parser.ExprHelper.NewComprehensionTwoVar: added
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/fileserver/matcher.go:209` github.com/google/cel-go/parser.NewGlobalVarArgMacro: signature-changed
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/google/cel-go..v0.31.0: `modules/caddyhttp/fileserver/matcher.go:224` github.com/google/cel-go/parser.ExprHelper.AccuIdentName: added; github.com/google/cel-go/parser.ExprHelper.NewComprehensionTwoVar: added
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/prometheus/client_golang..v1.23.2: `modules/metrics/metrics.go:112` github.com/prometheus/client_golang/prometheus/promhttp.HandlerOpts: other
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/prometheus/client_golang..v1.23.2: `modules/metrics/metrics.go:114` github.com/prometheus/client_golang/prometheus/promhttp.HandlerOpts: other
- github.com/caddyserver/caddy/v2 v2.8.4, github.com/prometheus/client_golang..v1.23.2: `modules/metrics/metrics.go:118` github.com/prometheus/client_golang/prometheus/promhttp.HandlerOpts: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/helloworld/helloworld.pb.go:22` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/a_bit_of_everything.pb.go:32` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/echo_service.pb.go:28` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/enum_with_single_value.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/flow_combination.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/generate_unbound_methods.pb.go:27` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/ignore_comment.pb.go:22` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/non_standard_names.pb.go:22` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/openapi_merge_a.pb.go:25` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/openapi_merge_b.pb.go:25` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/remove_internal_comment.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/response_body_service.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/stream.pb.go:24` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/unannotated_echo_service.pb.go:29` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/use_go_template.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/visibility_rule_echo_service.pb.go:33` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/examplepb/wrappers.pb.go:23` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/oneofenum/oneof_enum.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/pathenum/path_enum.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/sub/message.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `examples/internal/proto/sub2/message.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `internal/descriptor/apiconfig/apiconfig.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `internal/descriptor/openapiconfig/openapiconfig.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `protoc-gen-openapiv2/options/annotations.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `protoc-gen-openapiv2/options/openapiv2.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `runtime/internal/examplepb/example.pb.go:24` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `runtime/internal/examplepb/non_standard_names.pb.go:23` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `runtime/internal/examplepb/proto2.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `runtime/internal/examplepb/proto3.pb.go:25` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `runtime/mux.go:235` google.golang.org/grpc/health/grpc_health_v1.HealthClient.List: added
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/grpc..v1.75.1: `runtime/mux.go:273` google.golang.org/grpc/health/grpc_health_v1.HealthClient.List: added
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/helloworld/helloworld.pb.go:22` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/a_bit_of_everything.pb.go:32` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/echo_service.pb.go:28` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/enum_with_single_value.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/flow_combination.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/generate_unbound_methods.pb.go:27` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/ignore_comment.pb.go:22` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/non_standard_names.pb.go:22` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/openapi_merge_a.pb.go:25` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/openapi_merge_b.pb.go:25` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/remove_internal_comment.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/response_body_service.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/stream.pb.go:24` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/unannotated_echo_service.pb.go:29` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/use_go_template.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/visibility_rule_echo_service.pb.go:33` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/examplepb/wrappers.pb.go:23` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/oneofenum/oneof_enum.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/pathenum/path_enum.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/sub/message.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `examples/internal/proto/sub2/message.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `internal/descriptor/apiconfig/apiconfig.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `internal/descriptor/openapiconfig/openapiconfig.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `protoc-gen-openapiv2/options/annotations.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `protoc-gen-openapiv2/options/openapiv2.pb.go:21` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `runtime/internal/examplepb/example.pb.go:24` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `runtime/internal/examplepb/non_standard_names.pb.go:23` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `runtime/internal/examplepb/proto2.pb.go:20` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- github.com/grpc-ecosystem/grpc-gateway/v2 v2.20.0, google.golang.org/protobuf..v1.36.12: `runtime/internal/examplepb/proto3.pb.go:25` google.golang.org/protobuf/runtime/protoimpl.MaxVersion: other
- k8s.io/kube-state-metrics/v2 v2.12.0, github.com/prometheus/client_golang..v1.23.2: `pkg/app/server.go:371` github.com/prometheus/client_golang/prometheus/promhttp.HandlerOpts: other
- k8s.io/kube-state-metrics/v2 v2.12.0, github.com/prometheus/common..v0.66.1: `pkg/app/server.go:371` github.com/prometheus/client_golang/prometheus/promhttp.HandlerOpts: other
- sigs.k8s.io/controller-runtime v0.18.4, github.com/prometheus/client_golang..v1.23.2: `pkg/metrics/server/server.go:221` github.com/prometheus/client_golang/prometheus/promhttp.HandlerOpts: other
- sigs.k8s.io/controller-runtime v0.18.4, github.com/prometheus/client_golang..v1.23.2: `pkg/metrics/server/server.go:222` github.com/prometheus/client_golang/prometheus/promhttp.HandlerOpts: other

Error lines in the consumer's code nothing reported (false negatives):

- none
