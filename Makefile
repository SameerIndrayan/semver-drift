.PHONY: build test vet bench

build:
	go build -o bin/semver-drift ./cmd/semver-drift

test:
	go test ./...

vet:
	go vet ./...
