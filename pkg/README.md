# pkg

Small, cross-cutting utilities shared by every service. **No domain code
lives here.** If a type talks about orders, stock or riders, it belongs to a
service, and other services learn about it through `/contracts`.

| Package | Use it for |
|---|---|
| `config` | Reading env vars into a config struct, reporting every problem at once |
| `logging` | JSON `slog` logger that adds `trace_id`, `span_id`, `correlation_id` |
| `telemetry` | OTel tracer/meter providers → OTLP collector; W3C propagators |
| `correlation` | Correlation ID middleware and context helpers (carried in OTel baggage) |
| `problem` | RFC 9457 problem+json errors |
| `httpx` | HTTP server with graceful shutdown, `/healthz` + `/readyz`, recoverer, access log |
| `postgres` | Instrumented pgx pool that waits for the database |
| `migrate` | Apply embedded migrations on start |
| `backoff` | Exponential backoff with jitter for retries |
| `events` | The event envelope |
| `outbox` | `Enqueue` in your transaction + `Relay` that publishes to Kafka |
| `inbox` | `Process` an event exactly once per consumer (`processed_events`) |
| `idempotency` | `Idempotency-Key` middleware with a Postgres store |
| `kafka` | franz-go client with tracing; `Consumer` with retries + DLQ |

Services copy `outbox/schema.sql`, `inbox/schema.sql` and
`idempotency/schema.sql` into their own migrations; the tables live in each
service's own database.

```go
// Emitting an event: business change and event commit together.
err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
    if err := repo.InsertOrder(ctx, tx, order); err != nil {
        return err
    }
    env, err := events.New(ctx, "OrderCreated", 1, payload)
    if err != nil {
        return err
    }
    return outbox.Enqueue(ctx, tx, kafka.TopicOrder, order.ID, env)
})

// Consuming: the handler's effects and the dedupe record commit together.
handler := func(ctx context.Context, m kafka.Message) error {
    _, err := inbox.Process(ctx, pool, "order.payment-events", m.Envelope.EventID,
        func(ctx context.Context, tx pgx.Tx) error { return saga.OnPayment(ctx, tx, m.Envelope) })
    return err
}
```

Unit tests: `go test ./...`. Integration tests (Docker):
`go test -tags=integration ./...`.
