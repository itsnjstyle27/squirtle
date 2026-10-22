# ADR-0004: Saga task log, commands for compensation, two-step holds

- **Status:** accepted
- **Date:** 2026-10-22

## Context

The checkout saga touches inventory and payment several times per order:
reserve, open an intent, confirm, commit, release, cancel, refund. Each call
can time out, fail, or succeed after the order has moved on: the user
cancelled, a hold expired, or the payment deadline passed. The order service
can also crash between any two steps.

Three questions had to be settled:

1. How does the orchestrator make a remote call "durable", so a crash
   neither loses the step nor runs its effect twice?
2. Should compensations (release stock, refund) be events that inventory and
   payment react to, or commands the saga sends?
3. When does a hold stop expiring, and when does it become a stock write-off?
   The spec only says "5-minute hold with TTL".

## Decision

### 1. A task log in the order database

Every step that needs another service is a row in `saga_tasks`, inserted
**in the same transaction** as the state change that requires it (the same
idea as the outbox, applied to commands). A runner:

1. claims due tasks with `FOR UPDATE SKIP LOCKED` and a lease, so replicas
   share the work and a crashed runner's tasks are picked up after the lease;
2. makes the gRPC call **outside** any transaction, with a deadline;
3. applies the outcome in a new transaction, under `SELECT ... FOR UPDATE`
   on the order, and marks the task done in that same transaction.

Failures are retried with jittered backoff; tasks that keep failing show up
in the ops console's "stuck sagas" table. Every remote method is idempotent
by order ID (or refund ID), so re-running a task after a crash is safe.

The outcome handler always looks at the order's **current** state. If the
order moved on while the call was in flight, the handler compensates instead
of advancing. Examples: a reservation that lands after the user cancelled is
released at once; an intent created for a closed order is cancelled; a
payment that succeeds after the order failed is refunded.

### 2. Compensations are commands over gRPC

inventory and payment consume no events. Releasing a hold, cancelling an
intent and refunding are gRPC calls from the task log, retried until they
succeed. Events remain statements of fact for whoever is interested
(fulfilment, notification, the saga itself).

### 3. Holds: reserve, confirm, convert

- **Reserve** (`ACTIVE`, 5-minute TTL): one conditional `UPDATE` per line,
  all lines in one transaction, so it is all or nothing.
- **Confirm** when the order is `PAID`: the hold stays `ACTIVE` but loses its
  TTL, so a paid order can never lose its stock to the sweeper. If the hold
  already expired (payment arrived at the last second), confirm fails and the
  saga cancels the order and refunds it.
- **Convert** when the bag is `PACKED`: the hold becomes `CONVERTED` and
  every held unit leaves `on_hand` and `reserved`. Picked units were sold;
  units the picker could not find were never really on the shelf. For such a
  product, inventory also sets available stock to zero (`on_hand =
  reserved`) and records a `picker_stockout` adjustment, so the store stops
  selling stock it does not have until staff recount. The saga has already
  refunded the missing units on `OrderPicked`.

## Consequences

- A crash at any point leaves either the pending task or its applied
  outcome, never neither. The 12 saga integration tests cover the races
  (timeout vs payment, cancel during reserve, hold expiry while payment is
  pending, payment outage).
- The orchestrator knows every service it commands. That coupling is the
  point of orchestration, and it keeps the whole flow readable in one
  package (`services/order/internal/saga`).
- Compensation latency depends on the target being up. While payment is
  down, cancels and refunds wait in the task log (visible in ops), and the
  circuit breaker keeps the retries cheap.
- inventory and payment never need to understand order states. Their APIs
  stay small and idempotent.

## Alternatives considered

- **Call, then write state** (no task log): a crash after the call and
  before the write loses the fact that stock is held. Rejected.
- **Choreography** (inventory releases on `PaymentFailed`, payment refunds
  on `OrderCancelled`): no single place shows the flow, and each service
  must understand the others' failure cases. The spec asks for
  orchestration.
- **Convert the hold on payment**: stock written off before anyone has
  looked at the shelf. Converting on packing writes off once, after the
  picker has confirmed what physically left the store, and a shortage the
  picker finds corrects the store's count straight away.
