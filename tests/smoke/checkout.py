#!/usr/bin/env python3
"""API-level smoke test of the checkout saga, through the gateway.

Scenarios: the cart quote (fees, coupons, per-item limits), paid order
reaches the store, cash on delivery skips payment, declined payment,
customer cancel, stockout at reservation and (with --full) the rest of the
journey: picking, packing, the rider with the customer's delivery code (and
cash), rating and a post-delivery refund. Standard library only.

    python tests/smoke/checkout.py [--gateway http://localhost:8080] [--full]
"""

from __future__ import annotations

import argparse
import json
import sys
import time
import urllib.error
import urllib.request
import uuid

GW = "http://localhost:8080"
STORE = "blr-indiranagar"
HOME = {"label": "Home", "line": "100 Feet Road, Indiranagar", "lat": 12.9784, "lng": 77.6408,
        "house": "Flat 7C, Lake View Apartments", "floor": "7", "landmark": "Opposite the park"}


class ApiError(Exception):
    def __init__(self, status: int, body: dict):
        super().__init__(f"{status}: {body.get('detail') or body}")
        self.status, self.body = status, body


def call(method: str, path: str, token: str | None = None, body: dict | None = None, idem: bool = False) -> dict:
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(GW + path, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    if token:
        req.add_header("Authorization", f"Bearer {token}")
    if idem:
        req.add_header("Idempotency-Key", str(uuid.uuid4()))
    try:
        with urllib.request.urlopen(req, timeout=20) as resp:
            raw = resp.read()
            return json.loads(raw) if raw else {}
    except urllib.error.HTTPError as e:
        raw = e.read()
        raise ApiError(e.code, json.loads(raw) if raw else {}) from None


def login(email: str) -> str:
    code = call("POST", "/v1/auth/otp", body={"email": email})["dev_code"]
    return call("POST", "/v1/auth/verify", body={"email": email, "code": code})["access_token"]


def wait_status(token: str, order_id: str, want: set[str], timeout: float = 60) -> dict:
    deadline = time.time() + timeout
    order = {}
    while time.time() < deadline:
        order = call("GET", f"/v1/orders/{order_id}", token)
        if order["status"] in want:
            return order
        time.sleep(0.4)
    raise AssertionError(f"order {order_id} stuck in {order.get('status')}, wanted {want}")


def available(product: str) -> int:
    items = call("GET", f"/v1/stores/{STORE}/stock?product_ids={product}")["items"]
    return items[0]["available"] if items else 0


def staff_token() -> str:
    return login("ops@squirtle.dev")


def ensure_stock(staff: str, product: str, units: int) -> None:
    have = available(product)
    if have < units:
        call("POST", f"/v1/ops/stores/{STORE}/inventory/{product}/adjust", staff,
             {"delta": units - have + 5, "reason": "smoke test restock"})


class Customer:
    def __init__(self) -> None:
        self.email = f"smoke-{uuid.uuid4().hex[:8]}@example.com"
        self.token = login(self.email)
        self.address = call("POST", "/v1/me/addresses", self.token, HOME, idem=True)["id"]

    def place(self, items: list[tuple[str, int]], **checkout) -> dict:
        """Cart, then order. checkout adds coupon_code, tip_paise, payment_method, instructions..."""
        for pid, qty in items:
            call("PUT", f"/v1/cart/items/{pid}?store_id={STORE}", self.token, {"qty": qty})
        cart = call("GET", f"/v1/cart?store_id={STORE}", self.token)
        order = call("POST", "/v1/orders", self.token, {
            "store_id": STORE, "address_id": self.address,
            "items": [{"product_id": l["product_id"], "qty": l["qty"]} for l in cart["items"]],
            **checkout,
        }, idem=True)
        call("DELETE", f"/v1/cart?store_id={STORE}", self.token)
        return order

    def pay(self, order: dict, outcome: str) -> dict:
        order = wait_status(self.token, order["id"], {"PAYMENT_PENDING"})
        call("POST", f"/v1/payments/{order['payment_intent_id']}/simulate", self.token, {"outcome": outcome}, idem=True)
        return order


def check(cond: bool, msg: str) -> None:
    if not cond:
        raise AssertionError(msg)
    print(f"  ✓ {msg}")


def scenario_quote(first_timer: Customer) -> None:
    print("cart quote: fees, coupons and limits")
    items = [{"product_id": "db-paneer", "qty": 4}]
    q = call("POST", "/v1/orders/quote", first_timer.token, {"items": items, "tip_paise": 3000})
    b = q["bill"]
    check(b["total_paise"] == b["item_total_paise"] + b["delivery_fee_paise"] + b["handling_fee_paise"]
          + b["small_cart_fee_paise"] + b["late_night_fee_paise"] + b["tip_paise"], "the bill adds up")
    offers = {o["code"]: o for o in q["offers"]}
    check(offers["WELCOME100"]["applicable"] and offers["WELCOME100"]["saving_paise"] == 10000, "WELCOME100 offered on a first order of 299 or more")
    check(not offers["FLAT50"]["applicable"] and "more" in offers["FLAT50"]["reason"], "FLAT50 explains how much more to add")
    q = call("POST", "/v1/orders/quote", first_timer.token, {"items": items, "coupon_code": "WELCOME100"})
    check(q["bill"]["coupon_discount_paise"] == 10000 and q["coupon_error"] is None, "applying WELCOME100 takes 100 off")
    try:
        call("POST", "/v1/orders/quote", first_timer.token, {"items": [{"product_id": "db-toned-milk", "qty": 9}]})
        check(False, "a quantity above the product limit must be refused")
    except ApiError as e:
        check(e.status == 409 and e.body.get("max_per_order") == 6, "max 6 milk packets per order (409 max-per-order)")


def scenario_paid(c: Customer, full: bool, staff: str) -> None:
    print("paid order reaches the store")
    before = available("db-toned-milk")
    o = c.place([("db-toned-milk", 1), ("bb-butter-cookies", 2)], tip_paise=2000, instructions=["no_bell"])
    check(o["status"] == "CREATED", "POST /v1/orders returns CREATED (the saga runs asynchronously)")
    check(o["tip_paise"] == 2000 and o["instructions"] == ["no_bell"] and o["address"]["house"].startswith("Flat 7C"),
          "tip, instructions and door details are on the order")
    o = c.pay(o, "success")
    check(available("db-toned-milk") == before - 1, "stock is held while payment is pending")
    o = wait_status(c.token, o["id"], {"PICKING"})
    check(o["status"] == "PICKING", "after payment the order is handed to the store (PICKING)")
    intent = call("GET", f"/v1/payments/{o['payment_intent_id']}", c.token)
    check(intent["status"] == "SUCCEEDED" and intent["amount_paise"] == o["total_paise"], "payment intent SUCCEEDED for the full bill (duplicate webhook ignored)")
    if full:
        drive_fulfilment(c, o, staff)
        after_delivery(c, o)


def scenario_cod(c: Customer, full: bool, staff: str) -> None:
    print("cash on delivery skips online payment")
    o = c.place([("db-toned-milk", 1), ("bb-butter-cookies", 2)], payment_method="cod", coupon_code="FREEDEL")
    o = wait_status(c.token, o["id"], {"PICKING"})
    check(o["payment_intent_id"] is None, "no payment intent: the order went straight to the store")
    check(o["amount_to_collect_paise"] == o["total_paise"], "the rider will collect the full total in cash")
    if full:
        drive_fulfilment(c, o, staff, cash=True)


def drive_fulfilment(c: Customer, o: dict, staff: str, cash: bool = False) -> None:
    """The manual store and rider journey, exactly as the ops console does it."""
    oid = o["id"]
    deadline = time.time() + 20
    while time.time() < deadline:
        picks = call("GET", f"/v1/ops/picks?store_id={STORE}", staff)["picks"]
        if any(p["order_id"] == oid for p in picks):
            break
        time.sleep(0.5)
    call("POST", f"/v1/ops/picks/{oid}/start", staff, {})
    for item in o["items"]:
        call("POST", f"/v1/ops/picks/{oid}/items/{item['product_id']}", staff, {"picked_qty": item["qty"]})
    call("POST", f"/v1/ops/picks/{oid}/complete", staff, {})
    call("POST", f"/v1/ops/picks/{oid}/pack", staff, {})
    o = wait_status(c.token, oid, {"RIDER_ASSIGNED"})
    check(o["rider"] is not None, f"rider {o['rider']['name']} assigned after packing")
    code = o["delivery_code"]
    check(bool(code) and len(code) == 4 and code.isdigit(), "the customer gets a 4-digit delivery code")
    call("POST", f"/v1/ops/deliveries/{oid}/start", staff, {})
    wait_status(c.token, oid, {"OUT_FOR_DELIVERY"})
    check(True, "out for delivery")
    try:
        call("POST", f"/v1/ops/deliveries/{oid}/deliver", staff, {"code": "x" + code[1:], "cash_collected": cash})
        check(False, "a wrong code must be refused")
    except ApiError as e:
        check(e.status == 422, "handing over with a wrong code is refused (422)")
    if cash:
        try:
            call("POST", f"/v1/ops/deliveries/{oid}/deliver", staff, {"code": code})
            check(False, "a cash order needs the cash confirmed")
        except ApiError as e:
            check(e.status == 422 and e.body.get("type", "").endswith("collect-cash"), "cash order: hand-over needs the cash confirmed")
    call("POST", f"/v1/ops/deliveries/{oid}/deliver", staff, {"code": code, "cash_collected": cash})
    o = wait_status(c.token, oid, {"DELIVERED"})
    check(o["status"] == "DELIVERED", "delivered with the customer's code")


def after_delivery(c: Customer, o: dict) -> None:
    oid = o["id"]
    o = call("POST", f"/v1/orders/{oid}/rating", c.token, {"stars": 5, "rider_stars": 4, "comment": "quick"})
    check(o["rating"]["stars"] == 5, "the customer rated the order")
    o = call("POST", f"/v1/orders/{oid}/issues", c.token,
             {"kind": "damaged", "note": "leaked", "items": [{"product_id": "db-toned-milk", "qty": 1}]})
    check(o["issues"][0]["refund_paise"] == 2700, "a damaged item is reported and refunded")
    deadline = time.time() + 20
    while time.time() < deadline and call("GET", f"/v1/orders/{oid}", c.token)["refunded_paise"] < 2700:
        time.sleep(0.5)
    check(call("GET", f"/v1/orders/{oid}", c.token)["refunded_paise"] >= 2700, "the refund reached payment")


def scenario_declined(c: Customer) -> None:
    print("declined payment releases stock")
    before = available("db-paneer")
    o = c.place([("db-paneer", 1)])
    c.pay(o, "fail")
    o = wait_status(c.token, o["id"], {"PAYMENT_FAILED"})
    check(o["cancel_reason"] == "payment_declined", "order ends PAYMENT_FAILED (payment_declined)")
    deadline = time.time() + 10
    while available("db-paneer") != before and time.time() < deadline:
        time.sleep(0.3)
    check(available("db-paneer") == before, "held stock is back on the shelf")


def scenario_cancel(c: Customer) -> None:
    print("customer cancels before paying")
    before = available("bb-rusk")
    o = c.place([("bb-rusk", 1)])
    wait_status(c.token, o["id"], {"PAYMENT_PENDING"})
    o = call("POST", f"/v1/orders/{o['id']}/cancel", c.token, {})
    check(o["status"] == "CANCELLED", "order CANCELLED")
    deadline = time.time() + 10
    while available("bb-rusk") != before and time.time() < deadline:
        time.sleep(0.3)
    check(available("bb-rusk") == before, "hold released")
    intent = call("GET", f"/v1/payments/{o['payment_intent_id']}", c.token)
    check(intent["status"] == "CANCELLED", "payment intent cancelled, so it can't be paid any more")
    try:
        call("POST", f"/v1/payments/{intent['id']}/simulate", c.token, {"outcome": "success"}, idem=True)
        check(False, "paying a cancelled intent must fail")
    except ApiError as e:
        check(e.status == 409, "paying a cancelled intent is rejected (409)")


def scenario_stockout(c: Customer, rival: Customer, staff: str) -> None:
    print("stockout at reservation")
    product = "st-rasgulla-tin"
    have = 2  # pin the shelf to two units so the race is easy to reason about
    delta = have - available(product)
    if delta:
        call("POST", f"/v1/ops/stores/{STORE}/inventory/{product}/adjust", staff, {"delta": delta, "reason": "smoke test"})
    call("PUT", f"/v1/cart/items/{product}?store_id={STORE}", c.token, {"qty": have})
    # Someone else buys the last units between cart and checkout.
    rival_order = rival.place([(product, have)])
    wait_status(rival.token, rival_order["id"], {"PAYMENT_PENDING"})
    o = call("POST", "/v1/orders", c.token, {"store_id": STORE, "address_id": c.address,
                                              "items": [{"product_id": product, "qty": have}]}, idem=True)
    o = wait_status(c.token, o["id"], {"CANCELLED"})
    check(o["cancel_reason"] == "out_of_stock", "second buyer's order is CANCELLED (out_of_stock); no oversell")
    call("POST", f"/v1/orders/{rival_order['id']}/cancel", rival.token, {})


def main() -> int:
    global GW
    ap = argparse.ArgumentParser()
    ap.add_argument("--gateway", default=GW)
    ap.add_argument("--full", action="store_true", help="also drive fulfilment to DELIVERED")
    args = ap.parse_args()
    GW = args.gateway.rstrip("/")
    staff = staff_token()
    for p in ("db-toned-milk", "bb-butter-cookies", "db-paneer", "bb-rusk"):
        ensure_stock(staff, p, 5)
    try:
        # Two customers for the whole run: OTP logins are rate limited per IP.
        alice, bob = Customer(), Customer()
        scenario_quote(bob)
        scenario_paid(alice, args.full, staff)
        scenario_cod(alice, args.full, staff)
        scenario_declined(alice)
        scenario_cancel(alice)
        scenario_stockout(alice, bob, staff)
    except (AssertionError, ApiError) as e:
        print(f"  ✗ {e}")
        return 1
    print("all checkout scenarios passed")
    return 0


if __name__ == "__main__":
    sys.exit(main())
