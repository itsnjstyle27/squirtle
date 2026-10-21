# tests

System-level tests. They run against the full stack (`make up`). Unit and
integration tests live next to the code in each Go module (`make test`,
`make test-int`).

| Path | Run with | Proves |
|---|---|---|
| `smoke/` | `make smoke` | API-level checkout through the gateway: happy path to DELIVERED, stockout, decline, cancel + refund, picker stockout |
| `k6/` | `make load` | 2,000 users racing for 20 SKUs with 5 units each: at most 100 reserve, zero oversell, nothing negative, holds reconcile |
| `chaos/kill_payment.py` | `make chaos` | Payment killed mid-checkout: the breaker opens, holds are released after the TTL, the lost-webhook payment is cancelled, no double charge |
| `chaos/poison_message.py` | `make chaos` | A malformed event is dead-lettered by each consumer without blocking the partition |
| `reconcile/` | `make reconcile` | Holds = CONVERTED + RELEASED + ACTIVE; reserved = units in active holds; no rider on two orders; no double charge or over-refund |
| `e2e/` | `make e2e` | Playwright: browse → sign in → cart → checkout → pay → pick → pack → rider → delivered, across both apps |

`make load` raises the gateway's rate limits for the run (2,000 sign-ins from
one IP would otherwise be throttled) and restores them afterwards. The chaos
test's `--fast` flag shortens the hold TTL to 60 s and the payment deadline
to 30 s, and restores the defaults when it finishes.

k6 writes its summary to `k6/results/` (git-ignored); the recorded numbers are in the
[top-level README](../README.md#tests-and-results).
