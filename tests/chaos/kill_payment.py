#!/usr/bin/env python3
"""Chaos: kill the payment service in the middle of checkouts.

  A. A customer clicks "pay"; payment is killed before the provider's webhook
     is delivered (the webhook dies with the process).
  B. Another customer checks out while payment is down: the saga cannot even
     open a payment intent; the circuit breaker opens.

Expected, once the hold TTL has passed and payment is back:
  - no stuck holds: every hold was released (sweeper + compensations)
  - no double charge: no intent charged twice, and A's intent was never paid
  - both orders end in a terminal state and every invariant reconciles

--fast shortens the timers (HOLD_TTL=60s, PAYMENT_TIMEOUT=30s) by restarting
inventory and order with overrides, and restores them afterwards. Without it
the real 5-minute TTL applies and the test takes about 7 minutes.

    python tests/chaos/kill_payment.py [--fast]
"""

from __future__ import annotations

import argparse
import os
import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "tests" / "smoke"))
import checkout as c  # noqa: E402  (reuse the smoke test's API helpers)

COMPOSE = ["docker", "compose", "-f", str(ROOT / "deploy" / "compose.yaml")]
if (ROOT / ".env").exists():  # same overrides as the Makefile
    COMPOSE += ["--env-file", str(ROOT / ".env")]
PRODUCT = "pc-hand-wash"


def compose(*args: str, env: dict | None = None) -> None:
    subprocess.run([*COMPOSE, *args], check=True, env={**os.environ, **(env or {})},
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def step(msg: str) -> None:
    print(f"\n▶ {msg}", flush=True)


def wait_for(desc: str, fn, timeout: float, every: float = 3):
    deadline = time.time() + timeout
    while time.time() < deadline:
        v = fn()
        if v:
            return v
        time.sleep(every)
    raise AssertionError(f"timed out waiting for {desc}")


def hold_stats(staff: str) -> dict:
    return c.call("GET", "/v1/ops/holds/stats", staff)["stats"]


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--fast", action="store_true")
    args = ap.parse_args()
    ttl, timeout = (60, 30) if args.fast else (300, 120)
    timers = {"HOLD_TTL": f"{ttl}s", "PAYMENT_TIMEOUT": f"{timeout}s"}

    try:
        if args.fast:
            step(f"restart inventory and order with HOLD_TTL={ttl}s PAYMENT_TIMEOUT={timeout}s")
            compose("up", "-d", "--wait", "inventory", "order", env=timers)
            time.sleep(15)  # let the restarted consumers rejoin their groups

        staff = c.staff_token()
        c.ensure_stock(staff, PRODUCT, 10)
        alice, bob = c.Customer(), c.Customer()
        stock_before = c.available(PRODUCT)

        step("A: customer pays, payment dies before the webhook arrives")
        order_a = alice.place([(PRODUCT, 1)])
        order_a = c.wait_status(alice.token, order_a["id"], {"PAYMENT_PENDING"})
        intent_a = order_a["payment_intent_id"]
        c.call("POST", f"/v1/payments/{intent_a}/simulate", alice.token, {"outcome": "success"}, idem=True)
        compose("kill", "payment")
        print("  payment killed ~immediately after the customer clicked pay (webhook delay is 1.5s)")

        step("B: checkout while payment is down")
        order_b = bob.place([(PRODUCT, 1)])
        order_b = c.wait_status(bob.token, order_b["id"], {"STOCK_RESERVED"})
        print(f"  B is stuck in {order_b['status']}: the saga keeps retrying CreateIntent, the breaker trips")
        # Five consecutive failures open the breaker; the saga's backoff spaces them out.
        breaker = wait_for("the payment breaker to open",
                           lambda: (lambda s: s if s["payment_breaker"] == "open" else None)(c.call("GET", "/v1/ops/orders/stats", staff)), 60, 2)
        sagas = c.call("GET", "/v1/ops/sagas", staff)["stuck_tasks"]
        c.check(True, f"payment breaker is {breaker['payment_breaker']}: calls fail fast instead of piling up "
                      f"({breaker['pending_saga_tasks']} saga tasks waiting, {len(sagas)} shown as stuck in ops)")
        c.check(c.available(PRODUCT) == stock_before - 2, "both orders hold stock while payment is down")

        step(f"wait for the hold TTL ({ttl}s) and the sweeper: no stuck holds")
        o_b = wait_for("B to fail on hold expiry", lambda: (lambda o: o if o["status"] == "PAYMENT_FAILED" else None)(
            c.call("GET", f"/v1/orders/{order_b['id']}", bob.token)), ttl + 60)
        c.check(o_b["cancel_reason"] == "hold_expired", "B ends PAYMENT_FAILED (hold_expired) without ever reaching payment")
        wait_for("stock to return", lambda: c.available(PRODUCT) == stock_before, 60)
        c.check(True, "both holds released after the TTL even with payment down")
        c.check(hold_stats(staff)["stuck"] == 0, "no ACTIVE hold is past its TTL")

        step("restart payment: the saga's pending compensations go through")
        compose("up", "-d", "--wait", "payment")
        o_a = wait_for("A to settle", lambda: (lambda o: o if o["status"] in ("PAYMENT_FAILED", "CANCELLED", "PICKING") else None)(
            c.call("GET", f"/v1/orders/{order_a['id']}", alice.token)), 120)
        intent = c.call("GET", f"/v1/payments/{intent_a}", alice.token)
        print(f"  A: order {o_a['status']} ({o_a['cancel_reason']}), intent {intent['status']}")
        c.check(intent["status"] == "CANCELLED", "A's lost-webhook payment was cancelled, never charged")
        c.check(o_a["status"] == "PAYMENT_FAILED", "A ends PAYMENT_FAILED once payment confirms the cancel")
        totals = c.call("GET", "/v1/ops/payments/totals", staff)
        c.check(totals["intents_charged_twice"] == 0 and totals["over_refunded"] == 0, "no double charge, no over-refund")
        rec = c.call("GET", "/v1/ops/inventory/reconcile", staff)
        c.check(rec["ok"], "inventory reconciles (holds balanced, reserved = ACTIVE hold units)")
        print("\nchaos test passed")
        return 0
    except (AssertionError, c.ApiError) as e:
        print(f"  ✗ {e}")
        return 1
    finally:
        compose("up", "-d", "--wait", "payment")
        if args.fast:
            compose("up", "-d", "--wait", "inventory", "order")  # restore the default timers


if __name__ == "__main__":
    sys.exit(main())
