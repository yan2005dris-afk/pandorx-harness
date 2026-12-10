.DEFAULT_GOAL := help

BIN_DIR := bin
BINARY := $(BIN_DIR)/pandorx
LOCAL_BIN ?= $(HOME)/.local/bin
PKG ?= ./...

.PHONY: help
help: ## Show this help message
	@echo "Available targets:"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-15s\033[0m %s\n", $$1, $$2}'

.PHONY: test
test: ## Run unit tests across all packages
	go test ./...

.PHONY: test-fast
test-fast: ## Run unit tests with failfast
	go test -failfast ./...

.PHONY: test-race
test-race: ## Run unit tests with data race detector
	go test -race ./...

.PHONY: test-pkg
test-pkg: ## Run tests for a specific package (e.g. make test-pkg PKG=./internal/project/app/search/...)
	go test -v $(PKG)

.PHONY: fmt
fmt: ## Auto-format Go code using gofmt
	gofmt -w ./cmd ./internal

.PHONY: fmt-check
fmt-check: ## Check that Go code is properly formatted
	@unformatted=$$(gofmt -l ./cmd ./internal); \
	if [ -n "$$unformatted" ]; then \
		echo "The following files are not formatted:"; \
		echo "$$unformatted"; \
		exit 1; \
	fi

.PHONY: vet
vet: ## Run go vet analysis
	go vet ./...

.PHONY: lint
lint: fmt vet ## Format and run go vet

.PHONY: lint-check
lint-check: fmt-check vet ## Verify formatting and run go vet (as in CI)

.PHONY: build
build: ## Build the pandorx binary into bin/
	@mkdir -p $(BIN_DIR)
	go build -o $(BINARY) ./cmd/pandorx

.PHONY: install
install: build ## Install pandorx binary into ~/.local/bin
	@mkdir -p $(LOCAL_BIN)
	install -m 755 $(BINARY) $(LOCAL_BIN)/pandorx

.PHONY: clean
clean: ## Remove built binaries and temporary test artifacts
	rm -rf $(BIN_DIR) .pandorx/worktrees/
