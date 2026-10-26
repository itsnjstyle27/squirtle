export type Category = {
  id: string;
  name: string;
  emoji: string;
  product_count: number;
};

export type Product = {
  id: string;
  category_id: string;
  name: string;
  brand: string;
  unit: string;
  price_paise: number;
  mrp_paise: number;
  emoji: string;
  active: boolean;
};

export type Store = {
  id: string;
  name: string;
  address: string;
  lat: number;
  lng: number;
  radius_m: number;
};

export type Serviceability = {
  serviceable: boolean;
  store?: Store;
  distance_m?: number;
  eta_minutes?: number;
};

export type User = {
  id: string;
  email: string;
  name: string;
  role: "customer" | "staff";
};

export type Address = {
  id: string;
  label: string;
  line: string;
  lat: number;
  lng: number;
};

export type OrderStatus =
  | "CREATED"
  | "STOCK_RESERVED"
  | "PAYMENT_PENDING"
  | "PAID"
  | "PICKING"
  | "PACKED"
  | "RIDER_ASSIGNED"
  | "OUT_FOR_DELIVERY"
  | "DELIVERED"
  | "PAYMENT_FAILED"
  | "CANCELLED";

export type OrderLine = {
  product_id: string;
  name: string;
  unit: string;
  emoji: string;
  unit_price_paise: number;
  qty: number;
  picked_qty: number | null;
};

export type Order = {
  id: string;
  user_id: string;
  customer_name: string;
  store: { id: string; name: string; lat: number; lng: number };
  address: { label: string; line: string; lat: number; lng: number };
  status: OrderStatus;
  subtotal_paise: number;
  delivery_fee_paise: number;
  total_paise: number;
  refunded_paise: number;
  payment_intent_id: string | null;
  payment_due_at: string | null;
  eta_minutes: number;
  rider: { id: string; name: string; phone: string } | null;
  /** 4-digit code to read out to the rider at the door; set once a rider is assigned. */
  delivery_code: string | null;
  cancel_reason: string | null;
  trace_id: string | null;
  created_at: string;
  updated_at: string;
  items?: OrderLine[];
  history?: { from: OrderStatus | null; to: OrderStatus; reason: string; at: string }[];
};

export type PaymentIntent = {
  id: string;
  order_id: string;
  amount_paise: number;
  status: "REQUIRES_PAYMENT" | "SUCCEEDED" | "FAILED" | "CANCELLED";
  failure_reason: string | null;
  refunded_paise: number;
};
