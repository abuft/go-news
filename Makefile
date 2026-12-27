# Makefile for the go-news workspace.
#
# All targets are meant to be run from the repository root: both binaries
# resolve ./articles.db relative to the working directory.

GO ?= go
MODULES ?= domain storage summarizer api worker
BIN_DIR ?= bin

.DEFAULT_GOAL := help
.PHONY: help build run-api run-worker backfill test test-race cover vet fmt fmt-check check clean

help: ## List available targets
	@awk 'BEGIN {FS = ":.*##"; printf "\nUsage:\n  make <target>\n\nTargets:\n"} /^[a-zA-Z0-9_-]+:.*?##/ { printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

build: ## Build the API and worker binaries into bin/
	@mkdir -p $(BIN_DIR)
	$(GO) build -o $(BIN_DIR)/api ./api/cmd/api
	$(GO) build -o $(BIN_DIR)/worker ./worker/cmd/worker

run-api: ## Run the HTTP API server
	$(GO) run ./api/cmd/api

run-worker: ## Run the feed worker
	$(GO) run ./worker/cmd/worker

backfill: ## Index all stored articles for semantic search and exit
	$(GO) run ./worker/cmd/worker -backfill

test: ## Run the tests of every module
	@set -e; for m in $(MODULES); do \
		echo "==> go test ./... in $$m"; \
		(cd $$m && $(GO) test ./...); \
	done

test-race: ## Run all tests with the race detector
	@set -e; for m in $(MODULES); do \
		echo "==> go test -race ./... in $$m"; \
		(cd $$m && $(GO) test -race ./...); \
	done

cover: ## Run all tests with coverage
	@set -e; for m in $(MODULES); do \
		echo "==> go test -cover ./... in $$m"; \
		(cd $$m && $(GO) test -cover ./...); \
	done

vet: ## Run go vet on every module
	@set -e; for m in $(MODULES); do \
		echo "==> go vet ./... in $$m"; \
		(cd $$m && $(GO) vet ./...); \
	done

fmt: ## Format all Go sources
	@gofmt -l -w $(MODULES)

fmt-check: ## Fail if any Go source is not gofmt-formatted
	@out="$$(gofmt -l $(MODULES))"; \
	if [ -n "$$out" ]; then \
		echo "Unformatted files:"; \
		echo "$$out"; \
		exit 1; \
	fi

check: fmt-check vet test ## Run the checks used by CI (format, vet, tests)

clean: ## Remove build artifacts
	rm -rf $(BIN_DIR)
