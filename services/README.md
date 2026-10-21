# services

One directory, and one Go module, per service:

```
services/<name>/
  cmd/<name>/main.go     wiring: config, telemetry, servers, graceful shutdown
  internal/api/          HTTP (chi) and gRPC handlers; no business rules
  internal/domain/       business rules and types; no HTTP/gRPC/SQL imports
  internal/store/        repositories (pgx, plain SQL)
  internal/events/       publishers (outbox) and consumers
  migrations/            golang-migrate SQL, embedded and applied on start
  .env.example           every env var the service reads
```

| Phase | Services |
|---|---|
| 1 | gateway, identity, catalog, inventory |
| 2 | cart, order, payment |
| 3 | fulfilment, notification |
