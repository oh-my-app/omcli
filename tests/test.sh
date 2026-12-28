#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
export CGO_ENABLED=0
go mod verify
go vet ./...
GOOS=darwin GOARCH=arm64 go vet ./...
go test -count=1 ./...
make build-cli
python3 tests/contract.py
