.PHONY: build test vet bench bench-real bench-sample study agree warnings eval js-test readme-images

build:
	go build -o bin/semver-drift ./cmd/semver-drift

test:
	go test ./...

vet:
	go vet ./...

bench:
	go run ./cmd/bench

bench-real:
	go run ./cmd/bench -real

# 30 pairs drawn by seed from data/sample, per stage median and p90 cold and cached (needs network)
bench-sample:
	go run ./cmd/bench -sample data/sample/releases.json -pairs 30 -seed issue-15 -n 3

# the study over data/sample; caches stay in .cache/ (needs network)
study:
	GOMODCACHE=$(CURDIR)/.cache/gomod GOCACHE=$(CURDIR)/.cache/gobuild go run ./cmd/study -cache .cache

# raw diff warnings against usage matched ones on real upgrades, checked with go build (needs network)
warnings:
	GOMODCACHE=$(CURDIR)/.cache/gomod GOCACHE=$(CURDIR)/.cache/gobuild go run ./cmd/warnings -cache .cache

# impact predictions against go build after go get on the pinned consumers in data/eval (needs network)
eval:
	GOMODCACHE=$(CURDIR)/.cache/gomod GOCACHE=$(CURDIR)/.cache/gobuild go run ./cmd/eval -cache .cache

# hand labels in data/labels.csv against data/results/study.json (offline)
agree:
	go run ./cmd/agree

js-test:
	cd extension && npm test
	node --test scripts/capture/frames.test.mjs

# the side panel screenshot and the impact gif in docs/img from real runs (needs chrome, ffmpeg and the study store)
readme-images:
	scripts/readme_images.sh
