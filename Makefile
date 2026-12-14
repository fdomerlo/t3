BINARY_NAME := t3
BUILD_DIR := bin
CMD_PATH := ./cmd/t3
INSTALL_DIR ?= $(if $(GOPATH),$(GOPATH)/bin,$(HOME)/.local/bin)

.PHONY: build install test vet clean

build:
	@mkdir -p $(BUILD_DIR)
	CGO_ENABLED=0 go build -trimpath -o $(BUILD_DIR)/$(BINARY_NAME) $(CMD_PATH)

install: build
	@mkdir -p $(INSTALL_DIR)
	install -m 0755 $(BUILD_DIR)/$(BINARY_NAME) $(INSTALL_DIR)/$(BINARY_NAME)

test:
	go test -v ./...

vet:
	go vet ./...

clean:
	rm -rf $(BUILD_DIR)
