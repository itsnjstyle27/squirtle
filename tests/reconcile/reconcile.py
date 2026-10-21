#!/usr/bin/env python3
"""Reconciliation: checks the system-wide invariants through the ops APIs.

  1. Holds:   total = CONVERTED + RELEASED + ACTIVE, and no ACTIVE hold is
              past its TTL (the sweeper is keeping up).
  2. Stock:   reserved = units in ACTIVE holds; nothing negative; reserved
              never exceeds on hand.
  3. Riders:  no rider is on two active orders; every lease matches a delivery.
  4. Money:   no intent was charged twice; no intent refunded beyond what it
              captured.

Exit code 0 when every invariant holds. Standard library only.

    python tests/reconcile/reconcile.py [--gateway http://localhost:8080]
"""

from __future__ import annotations

import argparse
import json
import sys
import urllib.request


def call(gw: str, method: str, path: str, token: str | None = None, body: dict | None = None) -> dict:
    req = urllib.request.Request(gw + path, method=method, data=json.dumps(body).encode() if body is not None else None)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", f"Bearer {token}")
    with urllib.request.urlopen(req, timeout=20) as r:
        return json.loads(r.read() or b"{}")


def staff_token(gw: str) -> str:
    code = call(gw, "POST", "/v1/auth/otp", body={"email": "ops@squirtle.dev"})["dev_code"]
    return call(gw, "POST", "/v1/auth/verify", body={"email": "ops@squirtle.dev", "code": code})["access_token"]


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--gateway", default="http://localhost:8080")
    args = ap.parse_args()
    gw = args.gateway.rstrip("/")
    tok = staff_token(gw)

    failures = 0

    def report(ok: bool, label: str, detail: str = "") -> None:
        nonlocal failures
        failures += 0 if ok else 1
        print(f"  {'✓' if ok else '✗'} {label}{(': ' + detail) if detail else ''}")

    print("holds")
    h = call(gw, "GET", "/v1/ops/holds/stats", tok)["stats"]
    report(h["total"] == h["converted"] + h["released"] + h["active"],
           "total = converted + released + active",
           f"{h['total']} = {h['converted']} + {h['released']} + {h['active']}")
    report(h["stuck"] == 0, "no ACTIVE hold past its TTL", f"{h['stuck']} stuck")

    print("stock")
    rec = call(gw, "GET", "/v1/ops/inventory/reconcile", tok)
    mism = rec.get("stock_mismatches") or []
    report(not mism, "reserved = units in ACTIVE holds, never negative, never above on hand",
           f"{len(mism)} mismatching rows" + (f" e.g. {mism[0]}" if mism else ""))

    print("riders")
    rc = call(gw, "GET", "/v1/ops/riders/check", tok)
    v = rc.get("violations") or []
    report(rc["ok"], "no rider on two active orders; leases match deliveries", f"{len(v)} violations" + (f" e.g. {v[0]}" if v else ""))

    print("money")
    p = call(gw, "GET", "/v1/ops/payments/totals", tok)
    report(p["intents_charged_twice"] == 0, "no intent charged twice", f"{p['intents_charged_twice']}")
    report(p["over_refunded"] == 0, "no intent refunded beyond its capture", f"{p['over_refunded']}")
    print(f"    captured ₹{p['captured_paise'] / 100:,.2f}, refunded ₹{p['refunded_paise'] / 100:,.2f}, "
          f"distinct webhook events {p['webhooks_seen']} ({p['webhooks_not_applied']} stale, ignored)")

    print("all invariants hold" if failures == 0 else f"{failures} invariant(s) violated")
    return 0 if failures == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
