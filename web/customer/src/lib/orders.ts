import type { Bill, Order, OrderStatus } from "./types";

export const TERMINAL: OrderStatus[] = ["DELIVERED", "PAYMENT_FAILED", "CANCELLED"];
export const CANCELLABLE: OrderStatus[] = ["CREATED", "STOCK_RESERVED", "PAYMENT_PENDING", "PAID", "PICKING"];

type Step = { status: OrderStatus; label: string; emoji: string };

const ONLINE: Step[] = [
  { status: "CREATED", label: "Order placed", emoji: "🧾" },
  { status: "STOCK_RESERVED", label: "Items reserved", emoji: "📦" },
  { status: "PAYMENT_PENDING", label: "Awaiting payment", emoji: "💳" },
  { status: "PAID", label: "Order confirmed", emoji: "✅" },
  { status: "PICKING", label: "Packing your order", emoji: "🛒" },
  { status: "PACKED", label: "Packed", emoji: "🛍️" },
  { status: "RIDER_ASSIGNED", label: "Delivery partner assigned", emoji: "🧑" },
  { status: "OUT_FOR_DELIVERY", label: "On the way", emoji: "🛵" },
  { status: "DELIVERED", label: "Delivered", emoji: "🏠" },
];

/** The customer-facing journey for this order: cash orders skip payment. */
export function journey(order: Pick<Order, "payment_method">): Step[] {
  if (order.payment_method !== "cod") return ONLINE;
  return ONLINE.filter((s) => s.status !== "PAYMENT_PENDING" && s.status !== "PAID").map((s) =>
    s.status === "STOCK_RESERVED" ? { ...s, label: "Order confirmed", emoji: "✅" } : s,
  );
}

const headlines: Record<OrderStatus, { title: string; sub: string }> = {
  CREATED: { title: "Placing your order", sub: "Checking stock at the store…" },
  STOCK_RESERVED: { title: "Order confirmed", sub: "Your items are reserved at the store" },
  PAYMENT_PENDING: { title: "Waiting for payment", sub: "Your items are held for you" },
  PAID: { title: "Order confirmed", sub: "Sending your order to the store…" },
  PICKING: { title: "Packing your order", sub: "The store is picking your items" },
  PACKED: { title: "Packed and ready", sub: "Finding a delivery partner nearby…" },
  RIDER_ASSIGNED: { title: "Delivery partner assigned", sub: "Your partner is picking up your order" },
  OUT_FOR_DELIVERY: { title: "On the way", sub: "Your delivery partner is heading to you" },
  DELIVERED: { title: "Delivered", sub: "Enjoy! Thanks for ordering with Squirtle" },
  PAYMENT_FAILED: { title: "Payment didn't go through", sub: "Nothing was charged, and your items went back on the shelf" },
  CANCELLED: { title: "Order cancelled", sub: "Any amount paid will be refunded" },
};

export function headline(status: OrderStatus) {
  return headlines[status];
}

const reasons: Record<string, string> = {
  out_of_stock: "Some items sold out before we could reserve them",
  user_cancelled: "You cancelled this order",
  payment_declined: "The payment was declined",
  payment_timeout: "Payment wasn't completed in time",
  hold_expired: "The reservation expired before payment completed",
  all_items_unavailable: "None of the items were available at the store",
};

export function reasonText(reason: string | null): string | null {
  if (!reason) return null;
  return reasons[reason] ?? reason.replaceAll("_", " ");
}

export function statusTone(status: OrderStatus): "good" | "bad" | "busy" {
  if (status === "DELIVERED") return "good";
  if (status === "PAYMENT_FAILED" || status === "CANCELLED") return "bad";
  return "busy";
}

export const INSTRUCTION_LABELS: Record<string, string> = {
  no_bell: "Avoid ringing the bell",
  leave_at_door: "Leave at the door",
  leave_with_guard: "Leave with security",
  no_call: "Avoid calling",
  pet_at_home: "Pet at home",
};

export const ISSUE_LABELS: Record<string, string> = {
  missing: "Item missing",
  damaged: "Item damaged or spilled",
  wrong_item: "Wrong item received",
  expired: "Item expired or stale",
};

/** The order's stored amounts as a Bill, for the shared bill card. */
export function billOf(o: Order): Bill {
  return {
    item_total_paise: o.subtotal_paise,
    mrp_total_paise: o.mrp_total_paise || o.subtotal_paise,
    delivery_fee_paise: o.delivery_fee_paise,
    handling_fee_paise: o.handling_fee_paise,
    small_cart_fee_paise: o.small_cart_fee_paise,
    late_night_fee_paise: o.late_night_fee_paise,
    coupon_code: o.coupon_code ?? undefined,
    coupon_discount_paise: o.coupon_discount_paise,
    item_discount_paise: o.item_discount_paise,
    tip_paise: o.tip_paise,
    total_paise: o.total_paise,
    savings_paise: Math.max(0, (o.mrp_total_paise || o.subtotal_paise) - o.subtotal_paise) + o.coupon_discount_paise,
    free_delivery_gap_paise: 0,
    small_cart_gap_paise: 0,
  };
}
