# tests

System-level tests (phase 4). Unit and integration tests live next to the
code in each Go module.

| Path | Tool | Proves |
|---|---|---|
| `e2e/` | Playwright | browse → cart → pay → pick → pack → assign → deliver |
| `k6/` | k6 | 2,000 users racing for 20 low-stock SKUs: zero oversell, `reserved` never negative |
| `chaos/` | scripts | killing payment mid-checkout leaves no stuck holds after the TTL and no double charge |
| `reconcile/` | script | holds = CONVERTED + RELEASED + ACTIVE; no rider on two active orders |
