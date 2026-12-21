VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -X github.com/n3rsti/delegate/internal/cli.Version=$(VERSION)

.PHONY: build test lint fmt tidy install clean

build:
	go build -ldflags "$(LDFLAGS)" -o bin/delegate ./cmd/delegate

test:
	go test ./...

lint:
	golangci-lint run

fmt:
	gofmt -w .

tidy:
	go mod tidy

install:
	go install -ldflags "$(LDFLAGS)" ./cmd/delegate

clean:
	rm -rf bin dist
