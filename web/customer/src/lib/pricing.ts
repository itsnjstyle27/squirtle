// Mirrors the order service's fee rule for display. The order service is the
// source of truth: it recomputes every price and fee when the order is placed.
export const FREE_DELIVERY_ABOVE = 19900; // ₹199
export const DELIVERY_FEE = 2500; // ₹25

export function deliveryFee(subtotalPaise: number): number {
  return subtotalPaise === 0 || subtotalPaise >= FREE_DELIVERY_ABOVE ? 0 : DELIVERY_FEE;
}
