.PHONY: build test vet bench bench-real js-test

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

js-test:
	cd extension && npm test
