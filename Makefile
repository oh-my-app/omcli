VERSION := $(shell cat VERSION)
BUILD = go build -mod=readonly -trimpath -buildvcs=false -ldflags '-s -w -X main.version=$(VERSION)'
export CGO_ENABLED = 0

.PHONY: build build-cli test
build:
	mkdir -p bin .build/darwin
	GOOS=darwin GOARCH=arm64 $(BUILD) -o .build/darwin/ ./cmd/omcli ./cmd/omcli-lockscreen ./cmd/omcli-sidecar
	cp .build/darwin/omcli .build/darwin/omcli-lockscreen .build/darwin/omcli-sidecar bin/

build-cli:
	mkdir -p bin .build/host
	$(BUILD) -o .build/host/omcli ./cmd/omcli
	cp .build/host/omcli bin/

test:
	sh tests/test.sh
