# Benchmark on 30 pairs drawn from the sample

Command, run twice in a row from the repository root on 2026-12-10
(15:40 and 15:44 UTC), Apple M3 Ultra (28 cores, 96 GiB), macOS 26.5.1,
Go 1.23.4, proxy.golang.org, default `GOMODCACHE`:

    go run ./cmd/bench -sample data/sample/releases.json -pairs 30 -seed issue-15 -n 3

Cold is the first `Diff` with an empty semver-drift cache for that pair.
Cached is the median of 3 later calls with a new analyzer on the same
cache (zips and extracted sources on disk, type-check again). Fetch does
not include the checksum database lookup that `semver-drift diff` adds.
Times in ms.
The verdicts of all 30 pairs are the same as in `data/results/study.json`.

## Run 1 (first run of these pairs on this machine)

| module | pair | step | status | incompatible | cold fetch | cold load | cold diff | cold total | cached fetch | cached load | cached diff | cached total |
|---|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| github.com/Microsoft/go-winio | v0.4.12..v0.4.13 | v0 | unknown | 0 | 559 | 2670 | 0.03 | 3229 | 6.4 | 493 | 0.01 | 500 |
| github.com/containerd/cgroups | v1.0.3..v1.0.4 | patch | unknown | 0 | 322 | 1769 | 0.00 | 2091 | 5.8 | 667 | 0.01 | 673 |
| github.com/coredns/corefile-migration | v1.0.0..v1.0.2 | patch | compatible | 0 | 157 | 2632 | 0.01 | 2788 | 1.6 | 504 | 0.02 | 506 |
| github.com/coreos/go-systemd/v22 | v22.5.0..v22.6.0 | minor | unknown | 0 | 187 | 925 | 0.00 | 1112 | 6.1 | 655 | 0.01 | 661 |
| github.com/google/cadvisor | v0.19.4..v0.19.5 | v0 | unknown | 0 | 1290 | 17359 | 0.01 | 18649 | 90 | 624 | 0.01 | 733 |
| github.com/google/cadvisor | v0.54.1..v0.55.0 | v0 | unknown | 0 | 1216 | 5938 | 0.01 | 7154 | 97 | 1501 | 0.01 | 1598 |
| github.com/google/cel-go | v0.14.0..v0.15.0 | v0 | compatible | 0 | 577 | 4090 | 8.4 | 4676 | 23 | 723 | 9.1 | 754 |
| github.com/google/cel-go | v0.23.2..v0.24.0 | v0 | breaking | 3 | 353 | 3050 | 9.8 | 3413 | 28 | 769 | 9.4 | 806 |
| github.com/google/cel-go | v0.30.0..v0.31.0 | v0 | breaking | 10 | 418 | 2999 | 11 | 3428 | 36 | 854 | 11 | 901 |
| github.com/onsi/ginkgo/v2 | v2.8.4..v2.9.0 | minor | breaking | 5 | 388 | 4521 | 1.5 | 4911 | 30 | 1047 | 1.6 | 1078 |
| github.com/onsi/gomega | v1.27.10..v1.28.0 | minor | breaking | 3 | 324 | 6030 | 1.8 | 6356 | 15 | 1004 | 1.2 | 1020 |
| github.com/opencontainers/runc | v1.2.1..v1.2.2 | patch | unknown | 0 | 1103 | 13918 | 0.02 | 15021 | 29 | 790 | 0.03 | 819 |
| github.com/opencontainers/selinux | v1.5.1..v1.5.2 | patch | compatible | 0 | 332 | 734 | 0.05 | 1066 | 1.9 | 371 | 0.05 | 373 |
| github.com/prometheus/common | v0.35.0..v0.36.0 | v0 | breaking | 1 | 1018 | 9779 | 0.70 | 10798 | 7.9 | 998 | 0.71 | 1007 |
| github.com/prometheus/common | v0.59.0..v0.59.1 | v0 | compatible | 0 | 602 | 12757 | 0.97 | 13360 | 8.8 | 956 | 1.00 | 966 |
| github.com/prometheus/common | v0.68.0..v0.68.1 | v0 | unknown | 0 | 585 | 44 | 0.01 | 629 | 11 | 35 | 0.01 | 46 |
| github.com/robfig/cron/v3 | v3.0.0..v3.0.1 | patch | breaking | 1 | 289 | 451 | 0.16 | 740 | 1.4 | 396 | 0.15 | 398 |
| github.com/stretchr/testify | v1.5.0..v1.5.1 | patch | breaking | 5 | 206 | 1068 | 1.4 | 1275 | 4.0 | 768 | 1.4 | 775 |
| go.etcd.io/etcd/api/v3 | v3.5.8..v3.5.9 | patch | compatible | 0 | 107 | 4757 | 4.8 | 4869 | 5.3 | 997 | 5.6 | 1008 |
| go.etcd.io/etcd/api/v3 | v3.5.9..v3.5.10 | patch | compatible | 0 | 105 | 9048 | 4.8 | 9157 | 5.3 | 1019 | 5.1 | 1030 |
| go.etcd.io/etcd/client/pkg/v3 | v3.6.5..v3.6.6 | patch | unknown | 0 | 226 | 35 | 0.01 | 261 | 8.6 | 32 | 0.01 | 40 |
| go.opentelemetry.io/contrib/instrumentation/github.com/emicklei/go-restful/otelrestful | v0.26.0..v0.26.1 | v0 | unknown | 0 | 186 | 399 | 0.01 | 585 | 1.4 | 35 | 0.02 | 37 |
| go.opentelemetry.io/contrib/instrumentation/github.com/emicklei/go-restful/otelrestful | v0.27.0..v0.28.0 | v0 | unknown | 0 | 156 | 286 | 0.01 | 442 | 2.4 | 37 | 0.01 | 39 |
| go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc | v1.22.0..v1.23.0 | minor | unknown | 0 | 169 | 5667 | 0.00 | 5836 | 2.4 | 978 | 0.00 | 980 |
| go.opentelemetry.io/otel/sdk | v1.11.2..v1.12.0 | minor | unknown | 0 | 193 | 1493 | 0.00 | 1685 | 7.0 | 517 | 0.00 | 523 |
| golang.org/x/net | v0.30.0..v0.31.0 | v0 | compatible | 0 | 815 | 6013 | 4.4 | 6833 | 65 | 1099 | 5.0 | 1170 |
| golang.org/x/oauth2 | v0.28.0..v0.29.0 | v0 | compatible | 0 | 185 | 1023 | 0.51 | 1209 | 7.8 | 844 | 0.45 | 853 |
| golang.org/x/sys | v0.25.0..v0.26.0 | v0 | compatible | 0 | 707 | 556 | 2.7 | 1265 | 70 | 540 | 2.5 | 617 |
| google.golang.org/grpc | v1.12.1..v1.12.2 | patch | unknown | 0 | 608 | 2861 | 0.01 | 3469 | 36 | 621 | 0.01 | 655 |
| google.golang.org/grpc | v1.40.1..v1.41.0 | minor | breaking | 7 | 920 | 8840 | 6.8 | 9768 | 64 | 1622 | 7.5 | 1698 |

pairs: 30 (8 breaking, 9 compatible, 13 unknown), cached runs per pair: 3, times in ms

| stage | cold median | cold p90 | cached median | cached p90 |
|---|---:|---:|---:|---:|
| fetch | 343 | 1018 | 8.3 | 65 |
| load | 2930 | 9779 | 745 | 1047 |
| diff | 0.10 | 6.8 | 0.10 | 7.5 |
| total | 3420 | 10798 | 765 | 1078 |

## Run 2 (same command, right after run 1)

| module | pair | step | status | incompatible | cold fetch | cold load | cold diff | cold total | cached fetch | cached load | cached diff | cached total |
|---|---|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| github.com/Microsoft/go-winio | v0.4.12..v0.4.13 | v0 | unknown | 0 | 376 | 610 | 0.02 | 985 | 6.7 | 471 | 0.01 | 478 |
| github.com/containerd/cgroups | v1.0.3..v1.0.4 | patch | unknown | 0 | 106 | 702 | 0.01 | 807 | 5.9 | 655 | 0.01 | 660 |
| github.com/coredns/corefile-migration | v1.0.0..v1.0.2 | patch | compatible | 0 | 70 | 817 | 0.02 | 888 | 1.6 | 502 | 0.02 | 503 |
| github.com/coreos/go-systemd/v22 | v22.5.0..v22.6.0 | minor | unknown | 0 | 133 | 663 | 0.00 | 796 | 6.0 | 639 | 0.00 | 645 |
| github.com/google/cadvisor | v0.19.4..v0.19.5 | v0 | unknown | 0 | 1762 | 833 | 0.01 | 2596 | 93 | 621 | 0.01 | 714 |
| github.com/google/cadvisor | v0.54.1..v0.55.0 | v0 | unknown | 0 | 1189 | 1682 | 0.01 | 2871 | 98 | 1443 | 0.01 | 1540 |
| github.com/google/cel-go | v0.14.0..v0.15.0 | v0 | compatible | 0 | 288 | 766 | 10 | 1064 | 22 | 707 | 8.7 | 737 |
| github.com/google/cel-go | v0.23.2..v0.24.0 | v0 | breaking | 3 | 358 | 832 | 9.7 | 1200 | 28 | 775 | 10 | 814 |
| github.com/google/cel-go | v0.30.0..v0.31.0 | v0 | breaking | 10 | 377 | 882 | 11 | 1270 | 36 | 801 | 11 | 848 |
| github.com/onsi/ginkgo/v2 | v2.8.4..v2.9.0 | minor | breaking | 5 | 395 | 1182 | 1.5 | 1578 | 30 | 1056 | 1.6 | 1088 |
| github.com/onsi/gomega | v1.27.10..v1.28.0 | minor | breaking | 3 | 238 | 1092 | 1.3 | 1332 | 16 | 980 | 1.3 | 997 |
| github.com/opencontainers/runc | v1.2.1..v1.2.2 | patch | unknown | 0 | 566 | 864 | 0.04 | 1430 | 30 | 783 | 0.06 | 820 |
| github.com/opencontainers/selinux | v1.5.1..v1.5.2 | patch | compatible | 0 | 256 | 410 | 0.10 | 666 | 2.0 | 384 | 0.05 | 386 |
| github.com/prometheus/common | v0.35.0..v0.36.0 | v0 | breaking | 1 | 207 | 1112 | 0.70 | 1320 | 7.1 | 1014 | 0.70 | 1022 |
| github.com/prometheus/common | v0.59.0..v0.59.1 | v0 | compatible | 0 | 474 | 1015 | 1.2 | 1490 | 9.1 | 983 | 0.96 | 993 |
| github.com/prometheus/common | v0.68.0..v0.68.1 | v0 | unknown | 0 | 444 | 38 | 0.01 | 482 | 11 | 38 | 0.01 | 50 |
| github.com/robfig/cron/v3 | v3.0.0..v3.0.1 | patch | breaking | 1 | 159 | 481 | 0.17 | 640 | 1.5 | 406 | 0.16 | 408 |
| github.com/stretchr/testify | v1.5.0..v1.5.1 | patch | breaking | 5 | 211 | 836 | 1.2 | 1048 | 3.9 | 786 | 1.3 | 792 |
| go.etcd.io/etcd/api/v3 | v3.5.8..v3.5.9 | patch | compatible | 0 | 428 | 1095 | 4.8 | 1527 | 5.7 | 1030 | 5.2 | 1042 |
| go.etcd.io/etcd/api/v3 | v3.5.9..v3.5.10 | patch | compatible | 0 | 392 | 1105 | 5.1 | 1502 | 5.4 | 1057 | 5.3 | 1067 |
| go.etcd.io/etcd/client/pkg/v3 | v3.6.5..v3.6.6 | patch | unknown | 0 | 387 | 42 | 0.05 | 429 | 9.3 | 38 | 0.01 | 47 |
| go.opentelemetry.io/contrib/instrumentation/github.com/emicklei/go-restful/otelrestful | v0.26.0..v0.26.1 | v0 | unknown | 0 | 223 | 48 | 0.02 | 271 | 2.6 | 38 | 0.01 | 41 |
| go.opentelemetry.io/contrib/instrumentation/github.com/emicklei/go-restful/otelrestful | v0.27.0..v0.28.0 | v0 | unknown | 0 | 126 | 43 | 0.01 | 169 | 1.6 | 42 | 0.01 | 43 |
| go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc | v1.22.0..v1.23.0 | minor | unknown | 0 | 175 | 1070 | 0.00 | 1246 | 2.5 | 993 | 0.00 | 995 |
| go.opentelemetry.io/otel/sdk | v1.11.2..v1.12.0 | minor | unknown | 0 | 508 | 524 | 0.00 | 1032 | 8.2 | 509 | 0.00 | 519 |
| golang.org/x/net | v0.30.0..v0.31.0 | v0 | compatible | 0 | 1007 | 1141 | 7.3 | 2156 | 66 | 1106 | 4.7 | 1175 |
| golang.org/x/oauth2 | v0.28.0..v0.29.0 | v0 | compatible | 0 | 236 | 884 | 0.47 | 1121 | 8.8 | 864 | 0.55 | 873 |
| golang.org/x/sys | v0.25.0..v0.26.0 | v0 | compatible | 0 | 1081 | 559 | 2.7 | 1643 | 75 | 550 | 2.6 | 623 |
| google.golang.org/grpc | v1.12.1..v1.12.2 | patch | unknown | 0 | 438 | 801 | 0.01 | 1239 | 34 | 631 | 0.01 | 668 |
| google.golang.org/grpc | v1.40.1..v1.41.0 | minor | breaking | 7 | 679 | 1784 | 7.8 | 2470 | 65 | 1659 | 7.6 | 1731 |

pairs: 30 (8 breaking, 9 compatible, 13 unknown), cached runs per pair: 3, times in ms

| stage | cold median | cold p90 | cached median | cached p90 |
|---|---:|---:|---:|---:|
| fetch | 377 | 1007 | 9.0 | 66 |
| load | 833 | 1141 | 741 | 1057 |
| diff | 0.14 | 7.8 | 0.11 | 7.6 |
| total | 1220 | 2156 | 765 | 1088 |
