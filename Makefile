.PHONY: build test vet bench bench-real study js-test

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

# the study over data/sample; caches stay in .cache/ (needs network)
study:
	GOMODCACHE=$(CURDIR)/.cache/gomod GOCACHE=$(CURDIR)/.cache/gobuild go run ./cmd/study -cache .cache

js-test:
	cd extension && npm test
