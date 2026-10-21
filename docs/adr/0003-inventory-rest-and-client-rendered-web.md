# ADR-0003: Inventory REST surface; client-rendered web apps

- **Status:** accepted
- **Date:** 2026-10-22

## Context

The spec lists inventory's interface as "gRPC + events". But the browser needs
serviceability and live stock badges, and the ops console needs stock
adjustments and hold inspection. Browsers cannot speak gRPC.

## Decision

1. **Inventory exposes a small REST API** next to its gRPC service:
   `GET /v1/serviceability`, `GET /v1/stores`, `GET /v1/stores/{id}/stock`,
   and staff-only `/v1/ops/...` endpoints. The gateway stays a plain reverse
   proxy with a route table, not a REST-to-gRPC translator. gRPC remains the
   contract for service-to-service calls (order, cart).
2. **The Next.js apps render on the client** and fetch through the gateway
   with TanStack Query. Next 16's Cache Components and Partial Prefetching are
   disabled: they target server-side data fetching, which this architecture
   deliberately does not use (the gateway is the only backend the browser
   knows).

## Consequences

- One more public surface on inventory to secure. The gateway's policy table
  marks `/v1/ops/*` staff-only, and the service checks the role header again.
- Translating at the gateway would have hidden inventory's REST surface but
  made the gateway service-aware. Keeping the gateway generic matters more
  here.
