# Squirtle ops console

Store staff UI on http://localhost:3001 (sign in as `ops@squirtle.dev`; the
dev OTP fills itself in).

| Page | What |
|---|---|
| Store floor | Live pick queue (kanban), pick lists with picked / partial / missing, pack; inventory table with stock adjustments |
| Riders | Live map of riders on the road, active deliveries (start / mark delivered), rider pool |
| System | Orders by saga state, payment breaker, hold accounting, reconciliation checks, stuck sagas, stuck holds, dead letters, with Jaeger trace links |

Live updates come from `GET /v1/ops/events/stream` (SSE via the gateway),
with polling as a fallback.

```bash
npm install
npm run dev     # :3001
npm run lint
```
