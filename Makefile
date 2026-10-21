# Squirtle developer commands.
#
# Needs GNU make and a POSIX shell. On Windows: `winget install ezwinports.make`
# and run make from Git Bash (or WSL). Every target is a plain command, so you
# can also copy it and run it by hand.

.DEFAULT_GOAL := help

COMPOSE    := docker compose -f deploy/compose.yaml $(if $(wildcard .env),--env-file .env,)
GO_MODULES := pkg $(patsubst %/go.mod,%,$(wildcard services/*/go.mod contracts/gen/go/go.mod))

GOLANGCI_LINT_VERSION := v2.15.0
BUF_VERSION           := v1.74.0

# Extra flags for `go test`, e.g. `make test GOTESTFLAGS=-race` (CI does this;
# the race detector needs cgo, which a plain Windows Go install lacks).
GOTESTFLAGS ?=

.PHONY: help up down nuke ps logs seed test test-int e2e load lint lint-go fmt proto tidy tools console

help: ## List targets
	@grep -hE '^[a-zA-Z0-9_-]+:.*## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*## "} {printf "  \033[36m%-9s\033[0m %s\n", $$1, $$2}'

# ---------------------------------------------------------------- stack ----

up: ## Build and start the stack, wait until healthy
	$(COMPOSE) up -d --build --wait --wait-timeout 300

down: ## Stop the stack (data volumes are kept)
	$(COMPOSE) --profile tools down

nuke: ## Stop the stack and delete all data volumes
	$(COMPOSE) --profile tools down -v --remove-orphans

ps: ## Show container status
	$(COMPOSE) ps

logs: ## Follow logs: make logs s="order payment"
	$(COMPOSE) logs -f --tail=100 $(s)

console: ## Start Redpanda Console on :8081 to browse topics
	$(COMPOSE) --profile tools up -d redpanda-console

seed: ## Load stores, catalog and stock (phase 1)
	@echo "seed: nothing to seed yet; catalog and inventory arrive in phase 1"

# ---------------------------------------------------------------- tests ----

test: ## Unit tests for every Go module
	@for m in $(GO_MODULES); do echo "==> $$m"; (cd $$m && go test $(GOTESTFLAGS) ./...) || exit 1; done

test-int: ## Integration tests with Testcontainers (needs Docker)
	@for m in $(GO_MODULES); do echo "==> $$m"; (cd $$m && go test -tags=integration -count=1 -timeout 10m $(GOTESTFLAGS) ./...) || exit 1; done

e2e: ## Playwright end-to-end suite (phase 4)
	@echo "e2e: the Playwright suite lands in phase 4 (tests/e2e)"

load: ## k6 load tests (phase 4)
	@echo "load: the k6 scenarios land in phase 4 (tests/k6)"

# ------------------------------------------------------------ code hygiene ----

lint: lint-go ## Run every linter (eslint/prettier join with the web apps)

lint-go:
	@./scripts/lint-go.sh

fmt: ## Format Go code (gofumpt + goimports via golangci-lint)
	@for m in $(GO_MODULES); do (cd $$m && golangci-lint fmt ./...) || exit 1; done

tidy: ## go mod tidy in every module
	@for m in $(GO_MODULES); do echo "==> $$m"; (cd $$m && go mod tidy) || exit 1; done

proto: ## Generate Go code from contracts/proto with buf
	@if ls contracts/proto/*/*/*.proto >/dev/null 2>&1; then cd contracts && buf lint && buf generate; \
	else echo "proto: no .proto files yet (phase 1)"; fi

tools: ## Install golangci-lint and buf into $(go env GOPATH)/bin
	go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)
	go install github.com/bufbuild/buf/cmd/buf@$(BUF_VERSION)
