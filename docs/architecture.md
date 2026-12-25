# Squirtle architecture

Squirtle is a 10-minute grocery delivery system for one city (Bengaluru), with
4 dark stores, each serving a 3 km radius, and 148 SKUs. It exists to
practise microservice patterns: boundaries, sync vs async calls, sagas,
idempotency, the outbox, and observability. Correctness beats feature count.

This document describes the system as built. Decisions and their trade-offs
are in [the ADRs](adr).

## 1. System context

```mermaid
flowchart LR
  shopper([Shopper]) --> customer[Customer app<br/>Next.js]
  staff([Store staff / ops]) --> ops[Ops console<br/>Next.js]
  customer -->|REST + SSE| gw
  ops -->|REST + SSE| gw
  subgraph squirtle [Squirtle backend]
    gw[gateway]
    gw --> identity & catalog & inventory & cart & order & payment & fulfilment & notification
    mockpsp[[Mock payment provider]] -.->|signed webhook| payment
  end
  squirtle -.->|OTLP| otel[(OTel Collector)]
  otel --> jaeger[(Jaeger)] & prom[(Prometheus)] --> grafana[(Grafana)]
```

The gateway is the only public entry point. It verifies JWTs against
identity's JWKS, applies Redis token-bucket rate limits (anonymous,
per-user, and a tight bucket for OTP endpoints), enforces a route policy
(public, customer, staff), strips any client-sent identity headers, and
forwards `X-User-ID`, `X-User-Role` and `X-User-Email`. Services check the
role again for staff routes.

## 2. Services and ownership

| Service | Owns (source of truth) | Store | Exposes | Publishes | Consumes |
|---|---|---|---|---|---|
| gateway | routing, JWT check, rate limits, CORS, correlation IDs | Redis | public REST | none | none |
| identity | users, addresses, OTP login, JWT signing keys | `identity` DB | REST, gRPC | none | none |
| catalog | products, categories, prices, search | `catalog` DB | REST, gRPC | none | none |
| inventory | stores, service areas, stock per store and SKU, holds | `inventory` DB | gRPC, REST ([ADR-0003](adr/0003-inventory-rest-and-client-rendered-web.md)) | `inventory.events` | none |
| cart | one cart per user per store | Redis | REST | none | none |
| order | orders, the saga state machine and task log | `orders` DB | REST | `order.events` | `payment.events`, `inventory.events`, `fulfilment.events` |
| payment | payment intents, refunds, provider webhooks | `payment` DB | REST, gRPC | `payment.events` | none |
| fulfilment | pick tasks, rider pool, rider leases, GPS simulator | `fulfilment` DB | REST (staff) | `fulfilment.events` | `order.events` |
| notification | live fan-out to browsers, dead-letter archive | `notification` DB | SSE, REST (staff) | none | all four domain topics, `dlq.events` |

Each service connects to **its own database with its own role**. Postgres
revokes `CONNECT` from everyone else, so a cross-service query fails at the
database. The only way to get another service's data is its API or its events.

inventory and payment consume no events. Everything the saga needs from them
(release a hold, cancel an intent, refund) is a **command** it sends over gRPC
and retries from its task log until it succeeds
([ADR-0004](adr/0004-saga-task-log-and-hold-lifecycle.md)).

## 3. How services talk

```mermaid
flowchart LR
  subgraph sync [Synchronous: gRPC, deadline on every call]
    direction LR
    o1[order] -->|address| id1[identity]
    o1 -->|price & validate lines| c1[catalog]
    o1 -->|reserve / confirm / commit / release| i1[inventory]
    o1 -->|intent / cancel / refund<br/>circuit breaker| p1[payment]
    ca[cart] -->|prices| c1
    ca -->|soft stock check| i1
  end
  subgraph async [Asynchronous: Kafka, at-least-once]
    direction LR
    ot[(order.events)] --> f2[fulfilment] & n2[notification]
    it[(inventory.events)] --> o2[order] & n2
    pt[(payment.events)] --> o2 & n2
    ft[(fulfilment.events)] --> o2 & n2
    dlq[(dlq.events)] --> n2
  end
```

**Rule of thumb.** Use a synchronous call when the caller cannot continue
without the answer *right now*, e.g. "can I hold 3 units?" before charging
someone. Publish an event when something happened and others may want to
react. The producer does not know or care who reacts.

Every gRPC call has a deadline (2 s per attempt by default). Only methods
the caller declares idempotent are retried, with jittered backoff. order's
calls to payment go through a circuit breaker: 5 consecutive infrastructure
failures open it for 10 s. Business errors (e.g. "intent already
cancelled") do not count. Clients re-resolve DNS at most every 2 s, so a
recreated container's new IP is found quickly
([ADR-0005](adr/0005-rider-leases-sse-and-dns.md)).

## 4. Events

Envelope and rules: [contracts/README.md](../contracts/README.md). Schemas:
[contracts/events](../contracts/events). Producers validate their payloads
against these schemas in contract tests.

| Event | Producer | Topic | Key | Meaning |
|---|---|---|---|---|
| OrderCreated | order | order.events | order_id | Order accepted with priced lines |
| OrderStatusChanged | order | order.events | order_id | Any state transition (drives live UIs) |
| OrderConfirmed | order | order.events | order_id | Paid online or cash on delivery, hold confirmed: the store should pick it. Carries placement time, payment method, total, tip, instructions and door details |
| OrderCancelled | order | order.events | order_id | Ended without delivery (user, stockout, payment failure, hold expiry) |
| StockReserved | inventory | inventory.events | store_id | Hold placed for an order (5 min TTL) |
| StockReservationFailed | inventory | inventory.events | store_id | Not enough stock for some line |
| StockReleased | inventory | inventory.events | store_id | Hold released (`expired`, or a reason the saga gave) |
| PaymentSucceeded | payment | payment.events | order_id | Provider confirmed the charge |
| PaymentFailed | payment | payment.events | order_id | Provider declined |
| RefundIssued | payment | payment.events | order_id | Full or partial refund done (carries the running total) |
| OrderPicked | fulfilment | fulfilment.events | order_id | Picker finished; lists picked quantities |
| OrderPacked | fulfilment | fulfilment.events | order_id | Bag sealed, ready for a rider |
| RiderAssigned | fulfilment | fulfilment.events | order_id | A rider holds the lease for this order; carries the customer's 4-digit delivery code |
| DeliveryStarted | fulfilment | fulfilment.events | order_id | Rider left the store |
| RiderLocationUpdated | fulfilment | fulfilment.events | order_id | Simulated GPS ping |
| OrderDelivered | fulfilment | fulfilment.events | order_id | Handed to the customer |

Inventory events are keyed by `store_id`, so all stock changes for one store
stay in order. Everything else is keyed by `order_id`.

## 5. Checkout saga

The order service is the **orchestrator**. The order row's `status` is the
saga state. Transitions not in the table below are rejected (all 121 pairs
are unit-tested).

```mermaid
stateDiagram-v2
  [*] --> CREATED
  CREATED --> STOCK_RESERVED: reserve ok
  CREATED --> CANCELLED: out of stock / user
  STOCK_RESERVED --> PAYMENT_PENDING: intent created
  STOCK_RESERVED --> PICKING: cash on delivery, hold confirmed
  STOCK_RESERVED --> PAYMENT_FAILED: hold expired
  STOCK_RESERVED --> CANCELLED: user (release)
  PAYMENT_PENDING --> PAID: PaymentSucceeded
  PAYMENT_PENDING --> PAYMENT_FAILED: declined / timeout / hold expired<br/>(cancel intent, release)
  PAYMENT_PENDING --> CANCELLED: user (cancel intent, release)
  PAID --> PICKING: hold confirmed → OrderConfirmed
  PAID --> CANCELLED: user, or hold lost (refund)
  PICKING --> PACKED: OrderPacked → commit hold
  PICKING --> CANCELLED: user (release, refund), or every item missing (commit hold, refund)
  PACKED --> RIDER_ASSIGNED: RiderAssigned
  RIDER_ASSIGNED --> OUT_FOR_DELIVERY: DeliveryStarted
  OUT_FOR_DELIVERY --> DELIVERED: OrderDelivered
  DELIVERED --> [*]
  PAYMENT_FAILED --> [*]
  CANCELLED --> [*]
```

### The task log

A step that needs another service is written to `saga_tasks` **in the same
transaction** as the state change that requires it. A runner claims due
tasks (`FOR UPDATE SKIP LOCKED` with a lease), makes the gRPC call outside
any transaction, then applies the outcome in a new transaction under the
order's row lock. Failures are retried with jittered backoff. A crash at
any point leaves either the task (it runs again) or its outcome (already
applied), never neither.

Because the outcome is applied against the order's *current* state, a late
answer compensates instead of advancing. For example, a reservation that
succeeds after the user cancelled is released at once.

| Task | Call | Outcome |
|---|---|---|
| `reserve_stock` | inventory.Reserve | ok → `STOCK_RESERVED` + `create_payment_intent`; shortage → `CANCELLED (out_of_stock)` |
| `create_payment_intent` | payment.CreateIntent (breaker) | → `PAYMENT_PENDING` with a payment deadline; if the order closed meanwhile → `cancel_payment_intent` |
| `cancel_payment_intent` | payment.CancelIntent | not paid → `PAYMENT_FAILED` + `release_hold`; already paid on a closed order → refund |
| `confirm_hold` | inventory.ConfirmHold | confirmed → `PICKING` + OrderConfirmed; hold already gone → `CANCELLED` + refund |
| `commit_hold` | inventory.CommitHold | held units leave stock; a product with missing units drops to zero available |
| `release_hold` | inventory.ReleaseHold | idempotent |
| `refund` | payment.Refund | idempotent per refund ID (`full`, `stockout`); capped by a CHECK constraint |

Time-based compensation:

- **Payment deadline.** A watchdog finds `PAYMENT_PENDING` orders past
  `payment_due_at` (2 min) and queues `cancel_payment_intent`. If payment
  already succeeded, the cancel says so and `PaymentSucceeded` wins the
  race.
- **Hold expiry.** inventory's sweeper releases holds past their TTL and
  publishes `StockReleased (expired)`. The saga then fails an unpaid order,
  or cancels the intent first if payment is pending.
- **Late payment.** `PaymentSucceeded` for an order that already failed or
  was cancelled triggers a full refund.

### Checkout pricing, cash on delivery and refunds

The bill is computed only on the server, by one pure function (`domain.Quote`)
used by both `POST /v1/orders/quote` (the cart page) and `POST /v1/orders`:
catalog prices, then delivery (free from ₹199), handling, small cart (below
₹99) and late night (11 pm to 6 am) fees, a coupon and the tip. A CHECK
constraint keeps the stored bill consistent.

Cash on delivery skips payment: after `reserve_stock` the saga queues
`confirm_hold` straight away and the order moves `STOCK_RESERVED → PICKING`.
Amounts that an online order would get back (missing items, cancellation) are
waived from the cash to collect instead of refunded. fulfilment computes the
same cash due from its own pick results and will not hand a cash order over
until the rider confirms the cash, and never without the customer's code.

After delivery, `POST /v1/orders/{id}/issues` refunds missing, damaged,
wrong or expired items within 48 hours, once per item, through the same
refund task. See [ADR-0006](adr/0006-checkout-pricing-cod-and-refunds.md).

### Hold lifecycle

`ACTIVE` (5 min TTL) → **confirmed** on `PAID` (still `ACTIVE`, TTL removed,
so a paid order never loses its stock) → `CONVERTED` on `PACKED`: every
held unit leaves `on_hand` and `reserved`. If the picker found fewer units
than were held, the shelf count was wrong, so that product's available stock
is set to zero and a `picker_stockout` adjustment is recorded.
Any other ending is `RELEASED` with a reason. Reconciliation checks
`total = active + converted + released` and `reserved = units in ACTIVE
holds` per SKU.

## 6. Reliability building blocks (`/pkg`)

| Problem | Pattern | Where |
|---|---|---|
| DB write and Kafka publish can diverge (dual write) | **Transactional outbox**: event row in the same tx, relay publishes | `pkg/outbox` |
| Kafka redelivers after crashes and rebalances | **Idempotent consumer**: `processed_events` row in the handler's tx | `pkg/inbox` |
| Client retries a POST after a timeout | **Idempotency-Key**: claim, run once, replay the stored response | `pkg/idempotency` |
| A message that can never succeed blocks its partition | **Retry with backoff, then dead-letter** to `dlq.events`; decode errors are permanent and skip the retries | `pkg/kafka` |
| Two replicas relay the same outbox | Advisory lock: one relay at a time keeps key order | `pkg/outbox` |
| Ordering | Partition by `order_id` / `store_id`; process each partition sequentially | `pkg/kafka` |
| Slow or dead dependencies | Deadlines, idempotent-only retries, circuit breaker | `pkg/grpcx`, order |
| Deploys and restarts | Graceful shutdown: readiness fails, HTTP drains, relay stops, consumers commit and leave, pools close | `pkg/app` |

Delivery is **at-least-once everywhere**. Exactly-once *effects* come from
idempotent handlers, never from the broker.

## 7. Real-time updates

notification consumes every domain topic, keeps a small index of which user
and store each order belongs to, and fans events out over Server-Sent
Events: customers get their own orders, staff get one store. The customer
stream replays missed events after a reconnect (`Last-Event-ID`, last hour).
Browsers read the streams with `fetch` because `EventSource` cannot send an
`Authorization` header
([ADR-0005](adr/0005-rider-leases-sse-and-dns.md)).

## 8. Observability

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
  (otelpgx), saga tasks (trace context stored on the task row), the outbox
  publish and every consumer. Jaeger at :16686; the ops console links each
  order to its trace.
- **Correlation ID**: minted at the edge, carried in OTel baggage and in every
  event envelope, logged on every line, returned as `X-Request-ID` and in
  problem+json errors.
- **Logs**: JSON via `slog` with `service`, `trace_id`, `span_id` and `correlation_id`.
- **Metrics**: OTLP to the collector, scraped by Prometheus. HTTP/gRPC
  latency, Go runtime, DB pools, outbox backlog and age, consumer outcomes,
  consumer lag, saga states and pending tasks, payment breaker state, active
  and stuck holds, rate-limit rejections. Grafana at :3030 has two
  dashboards, *Squirtle / Platform* and *Squirtle / Services*, generated by
  `scripts/gen_dashboard.py`.

## 9. Local deployment

One `docker compose` project (`deploy/compose.yaml`). Infrastructure:
Postgres 18 (one DB per service), Redis 8, Redpanda 26 (single node; topics
created by `redpanda-init`), OTel Collector, Jaeger 2, Prometheus 3,
Grafana 13. The nine services build from one distroless Dockerfile; the two
web apps from a Next.js standalone Dockerfile. Optional profiles: `tools`
(Redpanda Console) and `load` (k6).

## 10. Questions settled during the build

1. **Stockout at checkout.** `CREATED → CANCELLED` with reason
   `out_of_stock`, emitting OrderCancelled. No money moves.
2. **`OUT_FOR_DELIVERY` trigger.** A new event, `DeliveryStarted`, published
   when the rider leaves the store.
3. **`PAID → PICKING` trigger.** order confirms the hold, moves to
   `PICKING` and publishes `OrderConfirmed`, which carries everything
   fulfilment needs to open the pick task. fulfilment does not need to watch
   payment events.
4. **Inventory from the browser.** inventory exposes a small REST API of its
   own; the gateway stays a generic proxy
   ([ADR-0003](adr/0003-inventory-rest-and-client-rendered-web.md)).
