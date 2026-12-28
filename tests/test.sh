#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
export CGO_ENABLED=0
go mod verify
go vet ./...
GOOS=darwin GOARCH=arm64 go vet ./...
go test -count=1 ./...
# Use a compact fixture before the first release reservation on this branch.
OMCLI_TEST_VERSION=$(cat VERSION)
case "$OMCLI_TEST_VERSION" in
  2026.12.28.2) OMCLI_TEST_VERSION=261229.1 ;;
esac
export OMCLI_TEST_VERSION
make build-cli VERSION="$OMCLI_TEST_VERSION"
python3 tests/contract.py
