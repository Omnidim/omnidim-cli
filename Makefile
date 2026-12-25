.PHONY: build test lint generate snapshot

build:
	go build -o bin/omnidim ./cmd/omnidim

test:
	go test -race ./...

lint:
	golangci-lint run
	shellcheck script/install.sh

generate:
	go run ./cmd/gen-catalog

snapshot:
	goreleaser release --snapshot --clean
