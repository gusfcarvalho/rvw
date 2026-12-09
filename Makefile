VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X github.com/gusfcarvalho/rvw/internal/version.Version=$(VERSION)

.PHONY: build install test lint snapshot clean

build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o bin/rvw .

install:
	go install -trimpath -ldflags "$(LDFLAGS)" .

test:
	go test -race ./...

lint:
	golangci-lint run

snapshot:
	goreleaser release --snapshot --clean

clean:
	rm -rf bin dist
