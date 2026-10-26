# Squirtle

A city-scale, 10-minute grocery delivery system built to learn microservices:
service boundaries, sync vs async communication, an orchestrated checkout
saga, idempotency, the transactional outbox, and observability.

One city (Bengaluru), 4 dark stores with a 3 km radius each, 148 SKUs in 12
categories. Payments, riders and GPS are simulated. Everything runs locally
with Docker Compose: nine Go services, two Next.js apps, Postgres, Redis,
Redpanda and a full OpenTelemetry stack.

Functionally it follows Blinkit, India's 10-minute grocery app, step by step
(with its own name, logo and colours): sections and subcategories, search
suggestions, a server-priced cart with delivery, handling, small cart and late
night fees, coupons, rider tips, delivery instructions, online payment or cash
on delivery, a delivery PIN, live tracking, ratings, refunds for missing or
damaged items, and the store and rider apps behind it.

Under the hood the focus is correctness under failure: no oversold stock
under a 2,000-buyer race, no double charges when payment dies mid-checkout, no
rider on two orders, and every invariant checked by a reconciliation script.

## Contents

- [What you can do](#what-you-can-do)
- [Architecture](#architecture)
- [Run it](#run-it)
- [A walk through one order](#a-walk-through-one-order)
- [Patterns and why they are here](#patterns-and-why-they-are-here)
- [Tests and results](#tests-and-results)
- [Repository layout](#repository-layout)
- [Where this differs from the spec](#where-this-differs-from-the-spec)

## What you can do

| Customer app (:3000) | Store console (:3001) | Rider app (:3001/rider) |
|---|---|---|
| Pick a location; see "Delivery in N minutes" from the nearest dark store | Board of incoming orders across all stores, with SLA clocks from placement | Sign in as one of the store's delivery partners |
| Browse sections, categories and subcategories; sort; product pages with highlights and similar items | Pick sheet: mark each item found or missing, finish picking, pack | See the order to pick up: door details, instructions, note, items |
| Search with suggestions, recent and trending searches, local names ("pyaz", "doodh") | Cash to collect, tip and instructions on every order | Start the trip and follow it live on the map |
| Cart and checkout priced by the server: fees, free delivery progress, coupons with savings, tip, instructions | Inventory: stock per product, adjustments with reasons | On arrival, take the customer's 4-digit code (and the cash for a cash order) and hand over |
| Pay online (UPI, card, net banking on a sandbox) or cash on delivery | Riders map with live deliveries | |
| Track live: countdown from placement, stages, rider on the map, delivery PIN | System view: health, saga states, holds, money, dead letters, traces | |
| Rate the order and rider; report missing or damaged items for a refund; order again | | |
| Account: profile, addresses with flat, floor, landmark and receiver; help and FAQs | | |

Every store and rider step is manual by default, so you play each role. Set
`SIM_AUTO_STORE=true` and `SIM_AUTO_DELIVER=true` to let simulators run the
store and the ride instead.

## Architecture

```mermaid
flowchart LR
  subgraph web [Browsers]
    cust[Customer app :3000]
    ops[Ops console :3001]
  end
  cust & ops -->|REST + SSE| gw[gateway :8080<br/>JWT, rate limits, routing]
  gw --> identity & catalog & inventory & cart & order & payment & fulfilment & notification

  cart -. gRPC .-> catalog & inventory
  order -. gRPC .-> identity & catalog & inventory
  order -. gRPC + breaker .-> payment
  psp[[mock payment provider]] -. signed webhook .-> payment

  order & payment & fulfilment & inventory -- outbox --> k[(Redpanda)]
  k -- payment, inventory, fulfilment events --> order
  k -- order events --> fulfilment
  k -- all topics + DLQ --> notification
```

| Service | Owns | Store | Talks |
|---|---|---|---|
| **gateway** | routing, JWT verification (JWKS), rate limits, CORS, correlation IDs | Redis | REST in, reverse proxy out |
| **identity** | users, email OTP login, Ed25519 signing keys, addresses | Postgres | REST, gRPC `GetAddress` |
| **catalog** | categories, products, prices, typo-tolerant search | Postgres | REST, gRPC `GetProducts` |
| **inventory** | stores, service areas, stock per store and SKU, holds | Postgres | gRPC (reserve, confirm, commit, release), REST for the UI |
| **cart** | one cart per user per store | Redis | REST |
| **order** | orders and the checkout saga (orchestrator) | Postgres | REST; calls 4 services; consumes 3 topics |
| **payment** | payment intents, refunds, provider webhooks | Postgres | gRPC (intent, cancel, refund), REST for the pay page |
| **fulfilment** | pick tasks, rider pool, rider leases, GPS simulator | Postgres | REST (staff); consumes `order.events` |
| **notification** | live updates for browsers, the dead-letter archive | Postgres | SSE; consumes every topic |

Each service has **its own database and its own Postgres role**, and every
other role has `CONNECT` revoked, so a cross-service query fails at the
database. The only way to reach another service's data is its API or its
events.

**Sync or async?** A service makes a gRPC call when it cannot continue
without the answer right now ("can I hold 3 units?" before charging anyone).
It publishes an event when something happened and others may react
("payment succeeded"). Compensations that must happen, such as releasing a
hold or issuing a refund, are commands: the saga sends them over gRPC and
retries until they succeed. Events stay facts.

More detail: [docs/architecture.md](docs/architecture.md) (state machine,
event catalogue, tracing path) and the decision records in [docs/adr](docs/adr).
Every REST API has an OpenAPI 3.1 spec next to its code
(`services/<name>/openapi.yaml`). gRPC contracts are in
[contracts/proto](contracts/proto) and event schemas in
[contracts/events](contracts/events).

## Run it

| Tool | Version | Notes |
|---|---|---|
| Docker Desktop | 29+ | Compose v2; give it at least 6 GB RAM |
| GNU make | any | Windows: `winget install ezwinports.make`, then use Git Bash |
| Go | 1.27 | only for running tests or services outside Docker |
| Node.js | 22+ | only for the web apps outside Docker and for Playwright |
| Python | 3.11+ | smoke, chaos and reconciliation scripts (standard library only) |

```bash
cp .env.example .env     # optional; every default works
make up                  # build and start everything, wait until healthy
```

The first build takes a few minutes. Then open:

| URL | What |
|---|---|
| http://localhost:3000 | **Customer app.** Sign in with any email; in dev mode the code is shown on screen |
| http://localhost:3001 | **Ops console.** Sign in as `ops@squirtle.dev` (prefilled) |
| http://localhost:8080 | Gateway (the only public API entry point) |
| http://localhost:16686 | Jaeger: traces. Every order links to its trace from the ops console |
| http://localhost:3030 | Grafana: *Squirtle / Platform* and *Squirtle / Services* dashboards (no login) |
| http://localhost:9090 | Prometheus |
| http://localhost:8081 | Redpanda Console (`make console`) |

`make down` stops everything and keeps the data; `make nuke` deletes it too;
`make seed` puts stock back to the seeded levels. `make help` lists every
target.

To work on a web app with hot reload, stop its container
(`docker compose -f deploy/compose.yaml stop customer`) and run `npm run dev`
in `web/customer` (port 3000) or `web/ops` (port 3001). Both talk to the
gateway on :8080.

## A walk through one order

1. **Browse.** The customer picks a location. inventory answers which dark
   store covers it (nearest within 3 km) and shows live stock. Adding to the
   cart does a soft stock check and enforces each product's per-order limit;
   the cart only records intent.
2. **Check out.** The cart page asks order for a quote: the server prices the
   cart from catalog and applies every fee, the coupon and the tip. The
   customer adds door details, instructions, a tip, and picks online payment
   or cash on delivery.
3. **Place the order.** `POST /v1/orders` with an `Idempotency-Key`. order
   validates the address (identity), prices the lines again (catalog) and
   checks serviceability (inventory) synchronously, stores the order as
   `CREATED` with its full bill, and returns at once.
4. **Reserve.** The saga asks inventory to reserve every line atomically,
   one conditional `UPDATE ... WHERE on_hand - reserved >= qty` per line, all
   in one transaction. The hold lasts 5 minutes. If any line is short, the
   order is cancelled as `out_of_stock` before any money moves.
5. **Pay.** For online payment the saga opens a payment intent (behind a
   circuit breaker) and the customer pays on the sandbox page. The mock
   provider answers about 1.5 s later with an HMAC-signed webhook, which it
   **delivers twice** on purpose; payment applies it once. Cash on delivery
   skips this step entirely.
6. **Hand to the store.** The saga confirms the hold (it no longer expires),
   moves the order to `PICKING` and publishes `OrderConfirmed`, carrying the
   placement time, payment method, cash due, instructions and door details.
   The order appears on the store floor with its SLA clock running.
7. **Pick and pack.** A picker marks each line found or missing. Missing
   items are refunded automatically (or simply not collected, for cash).
   Packing converts the hold: the held units leave stock, and a product the
   picker could not find drops to zero available until staff recount it.
8. **Rider.** fulfilment assigns the nearest free rider with a compare-and-set
   lease (a unique index makes a double assignment impossible) and gives the
   customer a 4-digit delivery code. In the rider app the partner picks the bag
   up and rides; the customer watches the map over SSE.
9. **Hand over.** At the door the rider enters the customer's code, and
   confirms the cash for a cash order. The order is `DELIVERED`.
10. **After delivery.** The customer can rate the order and rider, report a
    missing or damaged item for a refund within 48 hours, or order again.

Each step changes the order's state in Postgres, writes an outbox row in the
same transaction, and shows up in one Jaeger trace. A customer can cancel
until the bag is packed: the saga releases stock and refunds whatever was
charged.

## Patterns and why they are here

| Problem | Pattern | Where | How it is proven |
|---|---|---|---|
| Two buyers grab the last unit | **Atomic conditional reserve**: one `UPDATE` per line with the stock check in its `WHERE`; lines sorted to avoid deadlocks | `services/inventory/internal/store` | 200 concurrent buyers for 10 units → exactly 10 holds; k6 race with 2,000 users → 0 oversold |
| Abandoned checkouts lock stock forever | **Hold TTL + sweeper**: holds expire after 5 min; a sweeper releases them with `FOR UPDATE SKIP LOCKED` | inventory | chaos test: holds released while payment is down |
| A checkout spans 4 services with no distributed transaction | **Orchestrated saga**: order owns an explicit state machine; each step is a durable task in `saga_tasks` written in the same transaction as the state change; outcomes apply under the order's row lock; late outcomes compensate instead of advancing | `services/order/internal/saga` | 121 transition pairs unit-tested; 12 saga scenarios against real Postgres (timeouts, races, cancels, stockouts, outages) |
| Saving to the DB and publishing to Kafka can diverge | **Transactional outbox**: the event row commits with the state change; a relay publishes it (advisory lock, so one relay per service and per-key order holds) | `pkg/outbox` | only committed events are published; 4 relays never publish twice |
| Kafka redelivers after crashes and rebalances | **Idempotent consumers**: a `processed_events` row in the handler's transaction | `pkg/inbox` | 10 concurrent deliveries of one event → one side effect; duplicate saga events apply once |
| A client retries a POST after a timeout | **Idempotency-Key**: claim the key, run once, replay the stored response | `pkg/idempotency` | 20 concurrent claims → one winner; same key with another body → 422 |
| Payment webhooks arrive twice, late or out of order | **Idempotent webhooks**: dedupe on the provider's event ID, conditional status updates, HMAC signatures | payment | duplicate webhooks apply once; a cancelled intent cannot be paid |
| One bad message blocks a partition | **Retry with backoff, then dead-letter** to `dlq.events`; notification archives every dead letter for the ops console | `pkg/kafka`, notification | poison-message chaos test |
| Order of events matters per order | **Partition keys**: `order_id` for order, payment and fulfilment topics; `store_id` for inventory | `pkg/kafka` | per-key order test |
| A rider on two orders | **Compare-and-set lease** plus a partial unique index on active deliveries | fulfilment | 8 concurrent assigners, 10 orders, 4 riders → 4 distinct riders, none doubled |
| A slow or dead dependency drags everyone down | **Deadline on every gRPC call, retries only for idempotent methods, circuit breaker** on order→payment, **graceful shutdown** (stop accepting, drain, stop relay, stop consumers, close) | `pkg/grpcx`, `pkg/app`, order | chaos test: the breaker opens and the saga recovers when payment returns |
| "What happened to order X?" across 9 services | **One trace per request**: OTel through HTTP, gRPC, SQL, the outbox row and every consumer; a correlation ID in baggage, logs, events and errors | `pkg/telemetry`, `pkg/outbox` | the ops console links each order to its Jaeger trace |
| Errors every client can handle | **RFC 7807 problem details** with `trace_id` and `correlation_id` | `pkg/problem` | contract in every OpenAPI spec |
| A tampered browser changes what is charged | **Server-side pricing**: the cart quote and order creation share one pure `Quote` function over catalog prices; the browser never sends a price | `services/order/internal/domain/pricing.go` | fee and coupon unit tests; smoke checks the bill adds up |
| A bill that does not add up | **Invariant in the database**: a CHECK constraint that total = items − item discount + every fee + tip | order migration 0004 | `TestBillAddsUp` mirrors the constraint |
| Cash orders cannot be refunded online | **Waive instead of refund**: for cash on delivery the saga lowers the cash to collect; fulfilment computes the same amount from what was picked | order saga, fulfilment | saga and fulfilment integration tests |
| A refund reported twice | **One issue per item per order** (unique key) and refund ids `issue-<product>` | order | `TestIssueReportRefundsEachItemOnce` |

## Tests and results

All results below were recorded on a laptop (Docker Desktop, Windows 11)
against the full compose stack.

| Command | What it does | Result |
|---|---|---|
| `make test` | Go unit tests in all 10 modules (state machine, pricing and coupons, routing, JWT, rate limiting, address validation, event contracts vs JSON Schemas) | pass |
| `make test-int` | Testcontainers integration tests against real Postgres 18 and Redpanda | pass (pkg, inventory, order saga with 15 scenarios including cash on delivery and issue refunds, payment, fulfilment including cash hand-over) |
| `make smoke` | API scenarios through the gateway: quote, coupons and limits; paid order to DELIVERED with the delivery code, rating and an issue refund; cash on delivery to DELIVERED; decline; cancel; stockout | pass (35 checks) |
| `make load` | **k6 race**: 2,000 users buy at the same instant from 20 SKUs with 5 units each | **100 reserved, 1,900 rejected `out_of_stock`, 0 oversold**, 0 negative rows, 0 hold mismatches; 0 of 14,759 HTTP requests failed; p95 2.5 s |
| `make chaos` | **Kill payment mid-checkout** (fast timers), then a **poison message** | pass; see below |
| `make reconcile` | Holds balance, reserved = units in active holds, no rider doubled, no double charge, no over-refund | all invariants hold (after the runs above: 426 holds = 5 converted + 414 released + 7 active, 0 stuck) |
| `make e2e` | **Playwright**: browse → sign in → cart → checkout (address, instruction, tip) → pay → pick → pack → rider app with the delivery code → delivered → rating, every step manual, across both apps | pass (about 12 s) |
| `make lint` | golangci-lint (10 modules), eslint + tsc (2 apps), Redocly (8 OpenAPI specs) | clean |

**Chaos: payment killed mid-checkout.** Customer A pays and payment is killed
before the provider's webhook arrives. Customer B checks out while payment is
down: the saga retries `CreateIntent` with backoff, and the circuit breaker
opens so further calls fail fast. After the hold TTL (shortened to 60 s for
the test):

- B ends `PAYMENT_FAILED (hold_expired)` and never reached payment.
- Both holds are released by the sweeper even with payment down; no active
  hold is past its TTL.
- When payment returns, the saga's pending compensation cancels A's intent:
  A's money was never taken, and A ends `PAYMENT_FAILED`.
- No intent charged twice, no over-refund, inventory reconciles.

**Chaos: poison message.** A malformed message published to `order.events`
fails to decode in both of that topic's consumers. A decode error is
permanent, so neither retries: fulfilment and notification each dead-letter
it after 1 attempt, with diagnostic headers, and it shows up in the ops
console's dead-letter table. The partition keeps flowing.

## Repository layout

```
services/<name>/    one Go module per service: cmd/, internal/, migrations/, openapi.yaml
pkg/                cross-cutting building blocks (outbox, inbox, idempotency, kafka, grpcx,
                    httpx, telemetry, problem, app); no domain code. See pkg/README.md
contracts/          protobuf (gRPC) and JSON Schemas (events): the only thing services share
web/customer        customer app (Next.js, Tailwind, shadcn/ui, TanStack Query, Leaflet)
web/ops             ops console: store floor, riders map, rider app, system health
deploy/             compose, Dockerfiles, Postgres init, Redpanda topics, OTel, Prometheus, Grafana
tests/              smoke, k6, chaos, reconcile, e2e (Playwright)
scripts/            linters, seed and dashboard generators
docs/               architecture.md and ADRs
```

## Where this differs from the spec

Each difference is deliberate, and most have an ADR:

- **Inventory has a small REST API** next to gRPC, because browsers need
  serviceability and stock badges. The gateway stays a generic proxy
  ([ADR-0003](docs/adr/0003-inventory-rest-and-client-rendered-web.md)).
- **Three extra events**: `OrderConfirmed` (a paid order handed to the store),
  `DeliveryStarted` (rider left the store, which drives `OUT_FOR_DELIVERY`)
  and `OrderStatusChanged` (one stream for live UIs).
- **inventory and payment consume no events.** Compensations are commands the
  saga sends over gRPC and retries from its task log, rather than reactions
  to events ([ADR-0004](docs/adr/0004-saga-task-log-and-hold-lifecycle.md)).
- **Holds are confirmed, then converted.** On payment the hold stops
  expiring; on packing the held units leave stock. If the picker found fewer
  units than were held, the shelf count was wrong, so that product's
  available stock is set to zero and the write-off is recorded.
- **SSE is read with `fetch`**, not `EventSource`, which cannot send an
  `Authorization` header ([ADR-0005](docs/adr/0005-rider-leases-sse-and-dns.md)).
- **Beyond the spec, Blinkit parity**: subcategories, search suggestions,
  server-side fees and coupons, tips, instructions, cash on delivery,
  delivery PIN, ratings, issue refunds, a rider app
  ([ADR-0006](docs/adr/0006-checkout-pricing-cod-and-refunds.md)).
- **Some infrastructure was skipped on purpose**: no Kubernetes, service mesh
  or schema registry ([ADR-0002](docs/adr/0002-deliberately-skipped-infrastructure.md)).
