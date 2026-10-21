# ADR-0002: Deliberately skipped infrastructure

- **Status:** accepted (living list, append as decisions come up)
- **Date:** 2026-10-21

## Context

The spec's rule: *if a choice adds infrastructure without teaching a
microservices concept, skip it and note it here.* This ADR is that list, so
"why don't we have X?" has a written answer.

## Decision

| Skipped | What it would add | Why not here | Revisit when |
|---|---|---|---|
| Kubernetes, Helm | Scheduling, self-healing, rolling deploys | Spec non-goal; Compose shows the same service topology | Deploying beyond one machine |
| Service mesh (Istio, Linkerd) | mTLS, retries and traffic policy outside the code | Spec non-goal; we write timeouts, retries and breakers in code to learn them | Many teams, many languages |
| Separate DB server per service | Physical isolation | Spec non-goal; per-service database + role gives the same boundary on a laptop | Real production |
| CDC / Debezium | Outbox relay from the WAL instead of polling | Spec non-goal; a polling relay teaches the same pattern | Publish latency or DB load matters |
| Event sourcing, wider CQRS | Events as the source of truth | Spec non-goal; one read model at most | None planned |
| Schema registry | Broker-side schema enforcement | JSON Schema files + contract tests teach versioning without another server | Many independent producer teams |
| API gateway product (Kong, Envoy, Traefik) | Off-the-shelf edge features | A ~300-line Go gateway shows routing, JWT checks, rate limits and request IDs explicitly | Needing plugins/WAF |
| sqlc / ORM | Generated or mapped queries | Hand-written SQL keeps the atomic stock `UPDATE`, `SKIP LOCKED` and advisory locks in plain view | Query count grows a lot |
| LISTEN/NOTIFY outbox wake-ups | Lower publish latency than polling | Polling every 250 ms is simple and good enough | Latency needs < 50 ms |
| Log aggregation (Loki, ELK) | Searchable logs across services | `trace_id`/`correlation_id` in JSON logs + `docker compose logs` + Jaeger cover the lesson | Logs needed after containers are gone |
| Secrets manager (Vault) | Secret rotation, auditing | Local dev values in `.env`; 12-factor env config is the lesson | Any shared environment |
| Redpanda Console (on by default) | Topic and message browser | Useful but not essential; kept behind `--profile tools` (`make console`) | n/a |

## Consequences

The stack stays small enough to run all nine services plus infrastructure on
a 16 GB laptop. Where we skip a production tool, the code says which concept
it would otherwise cover.
