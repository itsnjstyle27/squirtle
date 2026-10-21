#!/usr/bin/env python3
"""Chaos: publish a malformed message onto order.events.

Every consumer of that topic (fulfilment, notification) fails to decode it,
does not retry (a decode error is permanent), and dead-letters it to
dlq.events with diagnostic headers. Partitions keep flowing. The ops console's
System view and GET /v1/ops/dlq then list one entry per consumer group.

    python tests/chaos/poison_message.py
"""

from __future__ import annotations

import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "tests" / "smoke"))
import checkout as c  # noqa: E402

COMPOSE = ["docker", "compose", "-f", str(ROOT / "deploy" / "compose.yaml")]
if (ROOT / ".env").exists():  # same overrides as the Makefile
    COMPOSE += ["--env-file", str(ROOT / ".env")]


def main() -> int:
    staff = c.staff_token()
    before = c.call("GET", "/v1/ops/dlq", staff)["total"]
    print(f"dead letters before: {before}")
    subprocess.run([*COMPOSE, "exec", "-T", "redpanda", "rpk", "topic", "produce", "order.events", "-k", "poison"],
                   input=b"this is not an event envelope\n", check=True, stdout=subprocess.DEVNULL)
    print("published one malformed message to order.events")
    deadline = time.time() + 30
    after = before
    while time.time() < deadline:
        after = c.call("GET", "/v1/ops/dlq", staff)["total"]
        if after >= before + 2:
            break
        time.sleep(1)
    new = c.call("GET", f"/v1/ops/dlq?limit={after - before}", staff)["dead_letters"] if after > before else []
    for d in new:
        print(f"  dead-lettered by {d['consumer_group']:<12} after {d['attempts']} attempt(s): {d['error']}")
    groups = {d["consumer_group"] for d in new}
    ok = {"fulfilment", "notification"} <= groups
    print("poison message test passed" if ok else f"expected fulfilment and notification, got {groups}")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())
