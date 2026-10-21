# Squirtle architecture

Squirtle is a 10-minute grocery delivery system for one city (Bengaluru), with
4 dark stores, each serving a 3 km radius, and about 150 SKUs. It exists to
practise microservice patterns: boundaries, sync vs async calls, sagas,
idempotency, the outbox, and observability. Correctness beats feature count.

> Status: phase 0 (skeleton). Sections marked *planned* describe the design
> later phases implement. Each phase confirms or revises them before coding.

## 1. System context

```mermaid
flowchart LR
  shopper([Shopper]) --> customer[Customer app<br/>Next.js]
  staff([Store staff / ops]) --> ops[Ops console<br/>Next.js]
  customer -->|REST + SSE| gw
  ops -->|REST + SSE| gw
  subgraph squirtle [Squirtle backend]
    gw[gateway]
    gw --> identity & catalog & cart & order & payment & fulfilment & notification
    mockpsp[[Mock payment gateway]] -.->|webhook| payment
  end
  squirtle -.->|OTLP| otel[(OTel Collector)]
  otel --> jaeger[(Jaeger)] & prom[(Prometheus)] --> grafana[(Grafana)]
```

## 2. Services and ownership

| Service | Owns (source of truth) | Store | Exposes | Publishes | Consumes (*planned*) |
|---|---|---|---|---|---|
| gateway | routing, JWT check, rate limits, CORS, request IDs | Redis (rate limits) | public REST | none | none |
| identity | users, addresses, OTP login, JWT signing keys | `identity` DB | REST, gRPC | none | none |
| catalog | products, categories, prices, search | `catalog` DB | REST, gRPC | none | none |
| inventory | stores, service areas, stock per store/SKU, holds | `inventory` DB | gRPC | `inventory.events` | order events (cancel) |
| cart | one cart per user per store | Redis | REST | none | none |
| order | orders, saga state machine | `orders` DB | REST | `order.events` | payment, inventory, fulfilment events |
| payment | payment intents, webhooks, refunds | `payment` DB | REST, gRPC | `payment.events` | order events (refund on cancel) |
| fulfilment | pick tasks, rider pool, rider leases, location sim | `fulfilment` DB | REST | `fulfilment.events` | order, payment events |
| notification | live update fan-out to browsers | `notification` DB | SSE | none | all domain topics |

Each service connects to **its own database with its own role**. Postgres
revokes `CONNECT` from everyone else, so a cross-service query fails at the
database. The only way to get another service's data is its API or its events.

## 3. How services talk

```mermaid
flowchart LR
  subgraph sync [Synchronous: gRPC, deadline on every call]
    direction LR
    o1[order] -->|price & validate lines| c1[catalog]
    o1 -->|reserve / commit / release stock| i1[inventory]
    o1 -->|create intent / refund<br/>circuit breaker| p1[payment]
    ca[cart] -->|soft stock check| i1
    gw1[gateway] -->|serviceability, stock badges| i1
  end
  subgraph async [Asynchronous: Kafka, at-least-once]
    direction LR
    ot[(order.events)] --> f2[fulfilment] & n2[notification]
    it[(inventory.events)] --> o2[order] & n2
    pt[(payment.events)] --> o2 & n2
    ft[(fulfilment.events)] --> o2 & n2
  end
```

**Rule of thumb.** Use a synchronous call when the caller cannot continue
without the answer *right now*, e.g. "is this in stock?" before charging
someone. Publish an event when something happened and others may want to
react. The producer does not know or care who reacts. Events never ask for
anything ("ReserveStock" would be a command, not an event).

Every gRPC call has a deadline. Only idempotent calls are retried, with
jittered backoff. order→payment sits behind a circuit breaker (phase 4).

## 4. Events

Envelope and rules: [contracts/README.md](../contracts/README.md).

| Event | Producer | Topic | Key | Meaning |
|---|---|---|---|---|
| OrderCreated | order | order.events | order_id | Order accepted with priced lines |
| OrderCancelled | order | order.events | order_id | Order ended without delivery (user, stockout, payment failure) |
| StockReserved | inventory | inventory.events | store_id | Hold placed for an order (5 min TTL) |
| StockReservationFailed | inventory | inventory.events | store_id | Not enough stock for some line |
| StockReleased | inventory | inventory.events | store_id | Hold released (expired, cancelled, failed payment) |
| PaymentSucceeded | payment | payment.events | order_id | Gateway confirmed the charge |
| PaymentFailed | payment | payment.events | order_id | Gateway declined or timed out |
| RefundIssued | payment | payment.events | order_id | Full or partial refund done |
| OrderPicked | fulfilment | fulfilment.events | order_id | Picker finished (may list missing items) |
| OrderPacked | fulfilment | fulfilment.events | order_id | Bag sealed, ready for a rider |
| RiderAssigned | fulfilment | fulfilment.events | order_id | A rider holds the lease for this order |
| RiderLocationUpdated | fulfilment | fulfilment.events | order_id | Simulated GPS ping |
| OrderDelivered | fulfilment | fulfilment.events | order_id | Handed to the customer |

## 5. Checkout saga (*planned*, detailed in phase 2)

The order service is the **orchestrator**. It owns the state machine,
persists every transition, and decides the next step or compensation.
Transitions not listed are rejected.

```mermaid
stateDiagram-v2
  [*] --> CREATED
  CREATED --> STOCK_RESERVED: inventory.Reserve ok
  CREATED --> CANCELLED: stock unavailable
  STOCK_RESERVED --> PAYMENT_PENDING: payment intent created
  PAYMENT_PENDING --> PAID: PaymentSucceeded
  PAYMENT_PENDING --> PAYMENT_FAILED: PaymentFailed / timeout / hold expired<br/>(compensate: release stock)
  PAID --> PICKING
  PICKING --> PACKED: OrderPacked<br/>(missing items: partial refund)
  PACKED --> RIDER_ASSIGNED: RiderAssigned
  RIDER_ASSIGNED --> OUT_FOR_DELIVERY
  OUT_FOR_DELIVERY --> DELIVERED: OrderDelivered
  STOCK_RESERVED --> CANCELLED: user cancels (release)
  PAYMENT_PENDING --> CANCELLED: user cancels (release)
  PAID --> CANCELLED: user cancels (release + refund)
  PICKING --> CANCELLED: user cancels (release + refund)
  DELIVERED --> [*]
  PAYMENT_FAILED --> [*]
  CANCELLED --> [*]
```

## 6. Reliability building blocks (`/pkg`)

| Problem | Pattern | Where |
|---|---|---|
| DB write and Kafka publish can diverge (dual write) | **Transactional outbox**: event row in the same tx, relay publishes | `pkg/outbox` |
| Kafka redelivers after crashes and rebalances | **Idempotent consumer**: `processed_events` row in the handler's tx | `pkg/inbox` |
| Client retries a POST after a timeout | **Idempotency-Key**: claim, run once, replay stored response | `pkg/idempotency` |
| A message that can never succeed blocks its partition | **Retry with backoff, then dead-letter** to `dlq.events` | `pkg/kafka` |
| Two replicas relay the same outbox | Advisory lock: one relay at a time keeps key order | `pkg/outbox` |
| Ordering | Partition by `order_id` / `store_id`; process each partition sequentially | `pkg/kafka` |

Delivery is **at-least-once everywhere**. Exactly-once *effects* come from
idempotent handlers, never from the broker.

## 7. Observability

```mermaid
sequenceDiagram
  participant B as Browser
  participant G as gateway
  participant O as order
  participant DB as orders DB
  participant R as outbox relay
  participant K as Kafka
  participant F as fulfilment
  B->>G: POST /v1/orders (X-Request-ID)
  G->>O: traceparent + baggage(correlation_id)
  O->>DB: tx: insert order + outbox row (stores traceparent)
  R->>DB: poll outbox
  R->>K: publish (traceparent from the row)
  K->>F: consume → span continues the same trace
```

- **Traces**: one trace spans the HTTP request, gRPC calls, SQL queries
  (otelpgx), the outbox publish and every consumer. Jaeger at :16686.
- **Correlation ID**: minted at the edge, carried in OTel baggage and in every
  event envelope, logged on every line, returned as `X-Request-ID` and in
  problem+json errors.
- **Logs**: JSON via `slog` with `service`, `trace_id`, `span_id` and `correlation_id`.
- **Metrics**: OTLP to the collector, scraped by Prometheus. Built-in: HTTP/gRPC
  latency histograms, Go runtime, DB pool, `outbox.pending`,
  `outbox.oldest_pending_age`, `messaging.consumer.outcomes`, and Redpanda
  consumer lag. Grafana at :3030.

## 8. Local deployment

One `docker compose` project (`deploy/compose.yaml`). Infrastructure:
Postgres 18 (one DB per service), Redis 8, Redpanda 26 (single node; topics
created by `redpanda-init`), OTel Collector, Jaeger 2, Prometheus 3,
Grafana 13. Optional: Redpanda Console (`make console`).

## 9. Open questions for later phases

These come from the spec and will be settled in the relevant phase's plan:

1. **Stockout at checkout.** The state list has no terminal state for "could not
   reserve stock". Proposal: `CREATED → CANCELLED` with reason `out_of_stock`
   (emits OrderCancelled).
2. **`OUT_FOR_DELIVERY` trigger.** No listed event marks "rider left the store".
   Proposal: add `DeliveryStarted` (fulfilment) in phase 3.
3. **`PAID → PICKING` trigger.** Proposal: fulfilment builds its own copy of the
   order from OrderCreated and opens the pick task on PaymentSucceeded. order
   moves to PICKING once it has committed the stock (hold → CONVERTED).
4. **How inventory is reached from the browser.** Inventory is gRPC-only, so the
   gateway translates `GET /v1/serviceability` and stock badges into gRPC
   calls (decided in phase 1).
