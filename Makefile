.DEFAULT_GOAL := help

GO        ?= go
GOBIN     := $(shell $(GO) env GOPATH)/bin
COVERFILE := coverage.out

# Library packages to measure coverage for. -coverpkg makes the black-box
# tests in tests/ count towards the packages they exercise.
COVERPKG := $(shell $(GO) list ./... | grep -vE '/(tests|internal/testutil)$$' | paste -sd, -)

# Pinned tool versions for consistency
GOLANGCI_LINT_VERSION := v2.15.0
GOVULNCHECK_VERSION   := v1.10.0

# golangci-lint is used from GOPATH/bin (install it with `make tools`).
# govulncheck is run with `go run`, so it is always built with the current toolchain
GOLANGCI_LINT := $(GOBIN)/golangci-lint
GOVULNCHECK   := $(GO) run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

.PHONY: help
help: ## Show available targets
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-10s\033[0m %s\n", $$1, $$2}'

.PHONY: lint
lint: ## Run all linters (gofmt, go mod tidy, go vet, golangci-lint, govulncheck)
	@echo "==> gofmt"
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then \
		echo "These files need formatting (run 'make fmt'):"; echo "$$unformatted"; exit 1; \
	fi
	@echo "==> go mod tidy check"
	@$(GO) mod tidy -diff
	@echo "==> go vet"
	@$(GO) vet ./...
	@echo "==> golangci-lint (includes staticcheck, gosec, errcheck, revive, ...)"
	@$(GOLANGCI_LINT) run ./...
	@echo "==> govulncheck"
	@$(GOVULNCHECK) ./...
	@echo "==> lint passed"

.PHONY: fmt
fmt: ## Format all Go code
	@gofmt -w .

.PHONY: test
test: ## Run tests and print total library coverage
	@$(GO) test -count=1 -coverpkg=$(COVERPKG) -coverprofile=$(COVERFILE) ./...
	@$(GO) tool cover -func=$(COVERFILE) | tail -1

.PHONY: test-race
test-race: ## Run tests with the race detector
	@$(GO) test -count=1 -race ./...

.PHONY: cover
cover: ## Print per-function coverage for the library packages
	@$(GO) test -count=1 -coverpkg=$(COVERPKG) -coverprofile=$(COVERFILE) ./... > /dev/null
	@$(GO) tool cover -func=$(COVERFILE)

.PHONY: check
check: lint test ## Run lint and tests (use before committing)

.PHONY: tools
tools: ## Install the pinned golangci-lint into GOPATH/bin
	$(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
