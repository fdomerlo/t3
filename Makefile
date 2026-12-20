BINARY_NAME := t3
BUILD_DIR := bin
DIST_DIR := dist
CMD_PATH := ./cmd/t3
INSTALL_DIR ?= $(if $(GOPATH),$(GOPATH)/bin,$(HOME)/.local/bin)

VERSION_PKG := github.com/fdomerlo/tui-task-traker/internal/version
DEFAULT_VERSION := v1.0.0
LATEST_TAG := $(shell git describe --tags --abbrev=0 2>/dev/null || echo v0.0.0)
VERSION ?= $(shell git describe --tags --dirty 2>/dev/null || echo $(DEFAULT_VERSION))
COMMIT ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo unknown)
BUILD_DATE ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -s -w \
	-X $(VERSION_PKG).Version=$(VERSION) \
	-X $(VERSION_PKG).Commit=$(COMMIT) \
	-X $(VERSION_PKG).Date=$(BUILD_DATE)

# SemVer automation: BUMP=patch|minor|major (or pass TAG=vX.Y.Z explicitly)
BUMP ?= minor
NEXT_VERSION := $(shell echo "$(LATEST_TAG)" | awk -F. -v bump="$(BUMP)" '{ \
	gsub(/^v/, "", $$1); \
	gsub(/-.*/, "", $$3); \
	maj=$$1+0; min=$$2+0; pat=$$3+0; \
	if (bump == "major") printf "v%d.0.0", maj+1; \
	else if (bump == "minor") printf "v%d.%d.0", maj, min+1; \
	else if (bump == "patch") printf "v%d.%d.%d", maj, min, pat+1; \
	else exit 1; \
}')
RELEASE_TAG ?= $(NEXT_VERSION)

PLATFORMS ?= linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64

.PHONY: build install test vet smoke dist tag release gh-release demo publish clean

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

smoke: build
	./scripts/smoke-e2e.sh $(BUILD_DIR)/$(BINARY_NAME)

dist:
	@rm -rf $(DIST_DIR)
	@mkdir -p $(DIST_DIR)/.stage
	@set -e; \
	for platform in $(PLATFORMS); do \
		os="$${platform%/*}"; \
		arch="$${platform#*/}"; \
		ext=""; \
		if [ "$$os" = "windows" ]; then ext=".exe"; fi; \
		pkg_name="$(BINARY_NAME)_$(VERSION)_$${os}_$${arch}"; \
		stage_dir="$(DIST_DIR)/.stage/$${pkg_name}"; \
		mkdir -p "$${stage_dir}"; \
		echo "Building $${pkg_name}..."; \
		CGO_ENABLED=0 GOOS="$$os" GOARCH="$$arch" go build -trimpath -ldflags "$(LDFLAGS)" -o "$${stage_dir}/$(BINARY_NAME)$${ext}" $(CMD_PATH); \
		cp README.md LICENSE "$${stage_dir}/"; \
		if [ "$$os" = "windows" ]; then \
			(cd "$(DIST_DIR)/.stage" && zip -qr "$(CURDIR)/$(DIST_DIR)/$${pkg_name}.zip" "$${pkg_name}"); \
		else \
			tar -C "$(DIST_DIR)/.stage" -czf "$(DIST_DIR)/$${pkg_name}.tar.gz" "$${pkg_name}"; \
		fi; \
	done
	@rm -rf $(DIST_DIR)/.stage
	@(cd "$(DIST_DIR)" && find . -maxdepth 1 -type f \( -name '*.tar.gz' -o -name '*.zip' \) | sed 's|^\./||' | sort | xargs sha256sum > checksums.txt)
	@echo "Distributables generated in $(DIST_DIR)/ for $(VERSION):"
	@ls -lh $(DIST_DIR)/

tag:
	@if [ -n "$$(git status --porcelain)" ]; then \
		echo "Error: working tree is not clean. Commit or stash changes before tagging." >&2; \
		exit 1; \
	fi
	@if [ -z "$(RELEASE_TAG)" ]; then \
		echo "Error: invalid BUMP='$(BUMP)' (expected patch, minor, or major)." >&2; \
		exit 1; \
	fi
	@if git rev-parse -q --verify "refs/tags/$(RELEASE_TAG)" >/dev/null; then \
		echo "Error: tag $(RELEASE_TAG) already exists." >&2; \
		exit 1; \
	fi
	git tag -a "$(RELEASE_TAG)" -m "Release $(RELEASE_TAG)"
	@echo "Created tag $(RELEASE_TAG)"

release: vet test tag
	$(MAKE) build dist VERSION=$(RELEASE_TAG)
	@echo ""
	@echo "Release $(RELEASE_TAG) ready."
	@echo "To publish to GitHub: git push origin main --tags"
	@echo "The Release workflow will run tests, build the assets, and create the GitHub release."
	@echo "Manual fallback: GH_TOKEN=<token> make gh-release"

gh-release:
	@command -v gh >/dev/null 2>&1 || { echo "Error: gh CLI is required." >&2; exit 1; }
	@test -d "$(DIST_DIR)" || { echo "Error: $(DIST_DIR)/ not found. Run 'make dist' first." >&2; exit 1; }
	@test -n "$$GH_TOKEN" || { echo "Error: define GH_TOKEN solo para este comando: GH_TOKEN=<token> make gh-release" >&2; exit 1; }
	GH_PROMPT_DISABLED=1 GH_NO_UPDATE_NOTIFIER=1 gh release create "$(LATEST_TAG)" $(DIST_DIR)/* --title "$(BINARY_NAME) $(LATEST_TAG)" --generate-notes

demo:
	@command -v vhs >/dev/null 2>&1 || { echo "Error: vhs CLI is required." >&2; exit 1; }
	vhs assets/demo.tape

publish: release
	@echo "Instalando $(RELEASE_TAG) en local..."
	$(MAKE) install VERSION=$(RELEASE_TAG)
	git push origin main --tags

clean:
	rm -rf $(BUILD_DIR) $(DIST_DIR)
