set shell := ["bash", "-euo", "pipefail", "-c"]

fmt:
    gofumpt -w .
    goimports -w .

fmt_check:
    test -z "$(gofumpt -l .)"
    test -z "$(goimports -l .)"

test:
    GOFLAGS=-buildvcs=false go test ./...

race:
    GOFLAGS=-buildvcs=false go test -race ./...

build:
    GOFLAGS=-buildvcs=false go build ./...

lint:
    GOFLAGS=-buildvcs=false golangci-lint run --timeout 5m ./...

ci: fmt_check lint test race build
