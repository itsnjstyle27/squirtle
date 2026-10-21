# ADR-0005: Rider leases, authenticated SSE, fast gRPC re-resolution

- **Status:** accepted
- **Date:** 2026-10-22

## Context

Three smaller decisions came up in phases 3 and 4:

1. The spec requires that **no rider is ever on two orders**, even with
   several assigners running at once (replicas, or a retry overlapping a
   tick).
2. Live tracking needs a server push to the browser, and the gateway only
   accepts a bearer token. The browser's `EventSource` cannot set request
   headers.
3. The chaos test kills and restarts containers. A restarted container gets
   a new IP, and gRPC clients kept dialling the old one for up to 30 seconds.

## Decision

### 1. Rider assignment: compare-and-set plus a unique index

The assigner locks one packed order (`FOR UPDATE SKIP LOCKED`), ranks the
store's free riders by distance, and tries each in turn:

```sql
UPDATE riders SET status = 'ASSIGNED', current_order_id = $2, version = version + 1
WHERE id = $1 AND status = 'AVAILABLE' AND version = $3
```

Zero rows affected means another assigner took that rider, so it tries the
next one. The delivery row and the `RiderAssigned` outbox event are written
in the same transaction. As a second line of defence, a partial unique index
(`deliveries (rider_id) WHERE status IN ('ASSIGNED', 'OUT_FOR_DELIVERY')`)
makes a double assignment impossible at the database level, whatever the
code does.

### 2. SSE read with `fetch`

The apps open the stream with `fetch` (sending `Authorization: Bearer ...`),
read the body as a text stream and parse `id:` / `event:` / `data:` lines
themselves. They reconnect with backoff and send `Last-Event-ID`, and the
customer stream replays the last hour of that user's events.

### 3. gRPC DNS re-resolution every 2 seconds

`pkg/grpcx` sets the DNS resolver's minimum re-resolution interval to 2 s
(the default is 30 s). After a connection failure, clients re-resolve almost
at once and reach the new container.

## Consequences

- The rider invariant holds under concurrency (integration test: 8 parallel
  assigners, 10 orders, 4 riders → 4 distinct riders) and is re-checked by
  `make reconcile` and `GET /v1/ops/riders/check`.
- No token in URLs or cookies: tokens never land in access logs or need CSRF
  protection. The cost is a few dozen lines of stream parsing and reconnect
  logic per app instead of the built-in `EventSource`.
- More DNS lookups during outages, which is negligible against Docker's
  embedded DNS.

## Alternatives considered

- **`SELECT ... FOR UPDATE` on the rider row**: also correct, but it holds a
  lock across the ranking loop and serialises assigners. The CAS keeps
  transactions short and lets assigners skip past each other.
- **Token in the query string for `EventSource`**: leaks into logs and
  browser history. **Cookie auth**: a second auth scheme just for one
  endpoint, plus CSRF handling. **WebSockets**: two-way, which is more than
  needed, and harder to proxy and replay.
- **Restart dependents** after a dependency restarts: hides the problem
  instead of fixing it.
