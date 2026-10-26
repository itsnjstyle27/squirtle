# ADR-0006: Server-side checkout pricing, cash on delivery and post-delivery refunds

- **Status:** accepted
- **Date:** 2026-10-27

## Context

To behave like a real quick-commerce app (Blinkit is the reference), the
checkout grew well beyond "items plus a delivery fee":

- fees: delivery (free above a threshold), handling, a small cart fee and a
  late night fee;
- coupons with minimum order values and first-order-only offers;
- a tip for the rider, delivery instructions and a note;
- cash on delivery as well as online payment;
- after delivery, ratings and refunds for missing or damaged items.

Three questions needed answers. Where is the bill computed? How does cash on
delivery fit a saga built around a payment intent? How are post-delivery
refunds kept safe?

## Decision

### 1. One pricing function, on the server, used twice

`domain.Quote` in the order service is a pure function: priced lines (from
catalog, never from the browser), a coupon code, a tip and the time go in; a
`Bill` comes out. The cart page calls `POST /v1/orders/quote` to show the bill
and every offer's saving or the reason it does not apply. `POST /v1/orders`
calls the same function again before storing the order. The browser never
sends a price or a fee.

The bill is stored on the order, and a CHECK constraint enforces that it adds
up: total = items − item discount + delivery + handling + small cart + late
night + tip. A free-delivery coupon discounts the fee, not the items, so the
item part of a discount is stored on its own.

Coupons and the fee policy live in code (`pricing.go`), not in a table: they
change with a deploy and are covered by unit tests. A promotions service
would be the next step if offers had to change without a release.

### 2. Cash on delivery skips the payment steps of the saga

One new legal transition: `STOCK_RESERVED → PICKING`. After reserving, a cash
order queues `confirm_hold` instead of `create_payment_intent`, so it reaches
the store without ever touching the payment service.

Money that would be refunded on an online order (missing items, a
cancellation) is instead **waived**: the saga records it as requested, and the
order's `amount_to_collect_paise` goes down. fulfilment computes the same cash
due from its own pick results, and the hand-over endpoint refuses a cash order
until the rider confirms the cash.

### 3. Issues after delivery are refunded once per item, through the saga

`POST /v1/orders/{id}/issues` is allowed within 48 hours of delivery, for
quantities the customer actually received, on online-paid orders. Each item
gets one row (unique on order and product) and one refund task with id
`<order>:issue-<product>`, capped by what remains refundable. The refund flows
through the same task log as every other refund, so it survives crashes and
retries without paying twice.

## Consequences

- The bill a customer sees is the bill they pay, and a database constraint
  guards it.
- Cash orders reuse the whole saga; the only new state-machine edge is
  covered by the 121-pair transition test.
- Cash orders cannot be refunded online after delivery (there is no wallet),
  so the app sends those customers to support. A wallet ("store credit")
  would close that gap.
- The delivery PIN (ADR-0005's handover) and the cash confirmation are both
  enforced by fulfilment, not by the UI.

## Alternatives considered

- **Compute fees in the browser** (as the first version did): simple, but a
  modified request could change the price, and two copies of the rules drift.
- **A separate pricing or promotions service**: cleaner ownership, but one
  more synchronous call on every cart view. Worth it only when offers change
  independently of the order service.
- **Model cash on delivery as a payment intent that "succeeds" immediately**:
  no new transition, but the payment service would report money it never
  received, and refunds on cancel would be paid out for cash never collected.
