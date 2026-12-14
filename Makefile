BINARY_NAME := t3
BUILD_DIR := bin
CMD_PATH := ./cmd/t3
INSTALL_DIR ?= $(if $(GOPATH),$(GOPATH)/bin,$(HOME)/.local/bin)

VERSION_PKG := github.com/fdomerlo/tui-task-traker/internal/version
DEFAULT_VERSION := v0.1.0
VERSION ?= $(shell git describe --tags --dirty 2>/dev/null || echo $(DEFAULT_VERSION))
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X $(VERSION_PKG).Version=$(VERSION) \
	-X $(VERSION_PKG).Commit=$(COMMIT) \
	-X $(VERSION_PKG).Date=$(BUILD_DATE)

.PHONY: build install test vet clean

build:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_PATH)

install: build
	@mkdir -p $(INSTALL_DIR)
	install -m 0755 $(BUILD_DIR)/$(BINARY_NAME) $(INSTALL_DIR)/$(BINARY_NAME)

test:
	go test -v ./...

vet:
	go vet ./...

clean:
	rm -rf $(BUILD_DIR)
