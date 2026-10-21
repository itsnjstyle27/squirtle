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

PYTHON ?= python3
# The load test's 2,000 virtual users share one IP, so per-IP limits are lifted for it.
LOAD_LIMITS := RATE_LIMIT_ANON_RPS=100000 RATE_LIMIT_ANON_BURST=100000 RATE_LIMIT_USER_RPS=1000                RATE_LIMIT_USER_BURST=1000 RATE_LIMIT_AUTH_PER_MIN=10000000 RATE_LIMIT_AUTH_BURST=100000

.PHONY: help up down nuke ps logs seed test test-int e2e load chaos reconcile smoke lint lint-go lint-web lint-api fmt proto tidy tools console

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

seed: ## Reset stock to seed levels (catalog, stores and riders seed on first start)
	$(COMPOSE) exec -T -e PGPASSWORD=$${DB_PASSWORD_INVENTORY:-inventory_dev} postgres 		psql -q -v ON_ERROR_STOP=1 -h localhost -U inventory -d inventory -f - < deploy/seed/reset-stock.sql
	@echo "stock reset to seed levels"

# ---------------------------------------------------------------- tests ----

test: ## Unit tests for every Go module
	@for m in $(GO_MODULES); do echo "==> $$m"; (cd $$m && go test $(GOTESTFLAGS) ./...) || exit 1; done

test-int: ## Integration tests with Testcontainers (needs Docker)
	@for m in $(GO_MODULES); do echo "==> $$m"; (cd $$m && go test -tags=integration -count=1 -timeout 10m $(GOTESTFLAGS) ./...) || exit 1; done

e2e: ## Playwright: browse -> cart -> pay -> pick -> pack -> assign -> deliver (needs `make up`)
	cd tests/e2e && npm ci --no-audit --no-fund && npx playwright install chromium && npx playwright test

load: ## k6: 2,000 users race for 20 low-stock SKUs (zero oversell)
	$(LOAD_LIMITS) $(COMPOSE) up -d --wait gateway
	mkdir -p tests/k6/results
	$(LOAD_LIMITS) $(COMPOSE) --profile load run --rm k6 || (status=$$?; $(COMPOSE) up -d --wait gateway; exit $$status)
	$(COMPOSE) up -d --wait gateway

chaos: ## Kill payment mid-checkout (fast timers), then a poison message into the DLQ
	$(PYTHON) tests/chaos/kill_payment.py --fast
	$(PYTHON) tests/chaos/poison_message.py

reconcile: ## Check invariants: holds balance, stock, riders, money
	$(PYTHON) tests/reconcile/reconcile.py

smoke: ## API-level checkout scenarios through the gateway, to DELIVERED
	$(PYTHON) tests/smoke/checkout.py --full

# ------------------------------------------------------------ code hygiene ----

lint: lint-go lint-web lint-api ## Run every linter (golangci-lint, eslint, tsc, OpenAPI)

lint-go:
	@./scripts/lint-go.sh

lint-web:
	@for app in customer ops; do echo "==> web/$$app"; (cd web/$$app && npm run lint && npx tsc --noEmit) || exit 1; done

lint-api:
	@npx --yes @redocly/cli@2 lint services/*/openapi.yaml --format=summary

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
