# Squirtle

A city-scale, 10-minute grocery delivery system built to learn microservices:
service boundaries, sync vs async communication, an orchestrated checkout
saga, idempotency, the transactional outbox, and observability.

One city (Bengaluru), 4 dark stores with a 3 km radius each, about 150 SKUs.
Payments, riders and GPS are simulated. Everything runs locally with Docker
Compose.

> **Status: Phase 0 of 4 (repo skeleton) is done.** The services arrive in
> phases 1–3; see [the delivery plan](#delivery-plan).

## Architecture at a glance

Nine Go services behind a gateway. They call each other over gRPC when they
need an answer now, and publish Kafka events when something happened. Each
service owns its own database.

```mermaid
flowchart LR
  web[Customer app / Ops console] --> gw[gateway]
  gw --> identity & catalog & cart & order & payment & fulfilment & notification
  order -. gRPC .-> catalog & inventory & payment
  order & inventory & payment & fulfilment -- outbox --> kafka[(Redpanda)]
  kafka --> order & fulfilment & notification
```

Full design: [docs/architecture.md](docs/architecture.md). Key decisions:
[docs/adr](docs/adr).

## Prerequisites

| Tool | Version | Notes |
|---|---|---|
| Docker Desktop | 29+ | Compose v2; give it at least 6 GB RAM |
| Go | 1.27 | |
| GNU make | any | Windows: `winget install ezwinports.make`, then run make from Git Bash |
| golangci-lint, buf | pinned | `make tools` |
| pre-commit | 4+ | optional: `pip install pre-commit && pre-commit install` |

## Quick start

```bash
cp .env.example .env     # optional; the defaults work
make up                  # start the stack and wait until healthy
make test                # unit tests
make test-int            # integration tests (Testcontainers, needs Docker)
make down                # stop (make nuke also deletes data)
```

| URL | What |
|---|---|
| http://localhost:16686 | Jaeger (traces) |
| http://localhost:3030 | Grafana (dashboards, no login locally) |
| http://localhost:9090 | Prometheus |
| http://localhost:8081 | Redpanda Console (`make console`) |
| `localhost:5432` / `:6379` / `:19092` | Postgres / Redis / Kafka |

`make help` lists every target.

## Repository layout

```
services/<name>/    one Go module per service: cmd/, internal/{api,domain,store,events}, migrations/
pkg/                cross-cutting utilities only (no domain code); see pkg/README.md
contracts/          protobuf (gRPC) and JSON Schemas (events): the only thing services share
web/customer        customer app (Next.js)
web/ops             ops console (Next.js)
deploy/             compose, Postgres init, Redpanda topics, OTel, Prometheus, Grafana
docs/               architecture.md and ADRs
tests/              e2e (Playwright) and load (k6)
```

## Delivery plan

| Phase | Scope | Status |
|---|---|---|
| 0 | Repo skeleton, compose infra, shared `/pkg`, CI, ADRs | ✅ done |
| 1 | identity, catalog, inventory (+ seed), gateway; customer browse UI | next |
| 2 | cart, order, payment, checkout saga, outbox/consumers; checkout UI | |
| 3 | fulfilment, notification, rider simulator; tracking UI, ops console | |
| 4 | resilience (timeouts, retries, breaker, DLQ), dashboards, k6/chaos/E2E | |

## Test results

Phase 0 covers the shared building blocks. Integration tests run against real
Postgres 18 and Redpanda 26 containers.

| Package | What is proven |
|---|---|
| `pkg/outbox` | Only committed events are published; per-key order holds; failed publishes are retried; 4 concurrent relays never publish concurrently or twice |
| `pkg/inbox` | 10 concurrent deliveries of one event apply exactly one side effect; a failed handler rolls back fully and can retry |
| `pkg/idempotency` | 20 concurrent claims on one key → one winner; replay returns the stored response; reusing a key with a different body is rejected; expired leases are reclaimable |
| `pkg/kafka` | Transient failures retry; poison messages go to the DLQ with diagnostics; offsets commit (restart resumes, no reprocessing); per-key order holds |
| `pkg/migrate` | Migrations apply and re-running is a no-op |
| `pkg/httpx` | Readiness fails on dependency errors and while draining; graceful shutdown completes in-flight requests |

The spec's system-level tests (k6 oversell race, chaos, reconciliation,
Playwright) land in phase 4 and will be recorded here.
