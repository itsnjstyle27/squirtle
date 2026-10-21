# ADR-0001: Architecture baseline

- **Status:** accepted
- **Date:** 2026-10-21

## Context

Squirtle is a learning project. The aim is to practise the parts of
microservices that are hard to get right (boundaries, consistency without
distributed transactions, failure handling, observability) at a scale that
runs on one laptop with Docker Compose. Every choice should either teach one
of those concepts or stay out of the way.

## Decision

### 1. Repository and code layout

- One monorepo. Each service is **its own Go module**
  (`services/<name>/go.mod`) with `cmd/`, `internal/{api,domain,store,events}`
  and `migrations/`. A root `go.work` ties them together for local
  development. Docker builds run each module on its own (`GOWORK=off` plus
  `replace` directives), as an independently built artifact.
- `pkg/` is its own module for **cross-cutting utilities only**: logging,
  telemetry, problem+json, HTTP server/probes, outbox, inbox, idempotency,
  Kafka consumer, migrations. No domain types live there. Services share
  *contracts* (`/contracts`), never domain code.
- Inside a service: handlers → domain → repository. The domain package has no
  imports from HTTP, gRPC or SQL packages.

### 2. Communication

- **REST** at the edge, through the gateway only. The browser never talks to a
  service directly.
- **gRPC** (protobuf, buf) for internal calls whose answer the caller needs
  immediately (price lookup, stock reservation, payment intent). Every call
  has a deadline. Only idempotent calls are retried, with jittered backoff.
- **Kafka events** for facts other services react to. A producer never waits
  for a consumer.

### 3. Data

- One Postgres 18 container holding **a separate database and login role per
  service**. `CONNECT` on each database is revoked from `PUBLIC`, so isolation
  is enforced by Postgres, not by convention.
- Redis for carts and gateway rate limits.
- **Stock holds live in the inventory database, not in Redis** (a deliberate
  deviation from the original spec). The atomic
  `UPDATE … WHERE on_hand - reserved >= qty`, the hold row and its outbox
  event must commit together. A Redis hold would be a dual write, and the
  hold reconciliation (`ACTIVE + CONVERTED + RELEASED = total`) would no
  longer be checkable in one place.
- Migrations are embedded in each binary and applied on start
  (golang-migrate; advisory lock, so replicas don't race).
- Access is plain SQL through pgx, with no ORM and no code generator.

### 4. Messaging

- Redpanda (Kafka API), single node. **One topic per producing domain**
  (`order.events`, `inventory.events`, `payment.events`, `fulfilment.events`)
  plus `dlq.events`. Auto-creation is off; `redpanda-init` creates topics
  explicitly.
- Partition keys: `order_id` for order, payment and fulfilment events;
  `store_id` for inventory events.
- Payloads are JSON in a versioned envelope, described by JSON Schema in
  `/contracts/events`. Trace context travels in Kafka headers.
- **At-least-once** end to end: producers use the transactional outbox,
  consumers record `processed_events` in the same transaction as their
  effects, and failures retry with backoff before going to the DLQ.
- Kafka client: franz-go (pure Go, idempotent producer by default, maintained
  OTel plugin).

### 5. Observability

- OpenTelemetry SDK in every service, exporting OTLP to one Collector. The
  Collector sends traces to Jaeger and exposes metrics for Prometheus;
  Grafana reads both.
- A correlation ID is minted at the edge, carried in OTel baggage across
  HTTP/gRPC/Kafka and stored in every event envelope.
- Logs are JSON (`slog`) with `trace_id`, `span_id` and `correlation_id`.
- Errors are RFC 9457 problem+json, including `trace_id`.

## Consequences

- Each service can be read, built and tested alone. The cost is a few more
  `go.mod` files to keep tidy (`make tidy`).
- One Postgres container is a shared failure domain and a possible noisy
  neighbour. That is acceptable locally, and the logical isolation is real:
  splitting to separate servers later is a connection-string change.
- At-least-once delivery means every consumer and every sync endpoint that
  creates things must be idempotent. This is the intended lesson, but it is
  real work for every handler.
- Without a schema registry, contract drift is caught by contract tests that
  validate payloads against `/contracts/events` (phase 2), not by the broker.
- Polling the outbox adds up to ~250 ms of publish latency. That is fine for
  this domain; see ADR-0002.

## Alternatives considered

- **Single Go module.** Simpler dependency management, and `internal/` would
  still stop cross-service imports. Rejected: per-module builds make
  "independently deployable" concrete.
- **Choreographed saga** (every service reacts to the previous event). It
  teaches less about explicit state machines and compensations. The spec asks
  for orchestration.
- **Protobuf on Kafka with a schema registry.** Stronger typing, but more
  infrastructure. JSON plus schemas plus contract tests teaches the same
  versioning rules (ADR-0002).
- **segmentio/kafka-go or confluent-kafka-go.** The first has weaker
  idempotent-producer support; the second needs cgo.
