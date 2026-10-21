import type { OrderStatus } from "./types";

export const TERMINAL: OrderStatus[] = ["DELIVERED", "PAYMENT_FAILED", "CANCELLED"];
export const CANCELLABLE: OrderStatus[] = ["CREATED", "STOCK_RESERVED", "PAYMENT_PENDING", "PAID", "PICKING"];

/** The customer-facing journey, in order. */
export const JOURNEY: { status: OrderStatus; label: string; emoji: string }[] = [
  { status: "CREATED", label: "Order placed", emoji: "🧾" },
  { status: "STOCK_RESERVED", label: "Items reserved", emoji: "📦" },
  { status: "PAYMENT_PENDING", label: "Awaiting payment", emoji: "💳" },
  { status: "PAID", label: "Payment received", emoji: "✅" },
  { status: "PICKING", label: "Picking your items", emoji: "🛒" },
  { status: "PACKED", label: "Packed", emoji: "🛍️" },
  { status: "RIDER_ASSIGNED", label: "Rider assigned", emoji: "🧑‍🦱" },
  { status: "OUT_FOR_DELIVERY", label: "On the way", emoji: "🛵" },
  { status: "DELIVERED", label: "Delivered", emoji: "🏠" },
];

const headlines: Record<OrderStatus, { title: string; sub: string }> = {
  CREATED: { title: "Placing your order", sub: "Checking stock at the store…" },
  STOCK_RESERVED: { title: "Items reserved", sub: "Setting up your payment…" },
  PAYMENT_PENDING: { title: "Waiting for payment", sub: "Your items are held for you" },
  PAID: { title: "Payment received", sub: "Sending your order to the store…" },
  PICKING: { title: "Picking your items", sub: "The store is packing your order" },
  PACKED: { title: "Packed and ready", sub: "Finding a rider nearby…" },
  RIDER_ASSIGNED: { title: "Rider on the way to the store", sub: "Your order will be picked up shortly" },
  OUT_FOR_DELIVERY: { title: "On the way", sub: "Your rider is heading to you" },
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
