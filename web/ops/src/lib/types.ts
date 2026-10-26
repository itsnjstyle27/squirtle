export type Store = { id: string; name: string; address: string; lat: number; lng: number; radius_m: number };

export type Product = { id: string; name: string; unit: string; emoji: string; category_id: string; price_paise: number };

export type PickItem = { product_id: string; name: string; unit: string; emoji: string; qty: number; picked_qty: number | null; unit_price_paise: number };

export type Delivery = {
  order_id: string;
  rider_id: string;
  rider_name: string;
  status: "ASSIGNED" | "OUT_FOR_DELIVERY" | "DELIVERED" | "CANCELLED";
  from_lat: number;
  from_lng: number;
  to_lat: number;
  to_lng: number;
  duration_s: number;
  assigned_at: string;
  started_at: string | null;
};

export type PickTask = {
  order_id: string;
  store_id: string;
  store_name: string;
  customer_name: string;
  address_label: string;
  address_line: string;
  address_lat: number;
  address_lng: number;
  status: "QUEUED" | "PICKING" | "PICKED" | "PACKED" | "CANCELLED";
  eta_minutes: number;
  created_at: string;
  items: PickItem[];
  delivery: Delivery | null;
  /** When the customer placed the order: the SLA clock starts here. */
  placed_at: string;
  payment_method: "online" | "cod";
  total_paise: number;
  tip_paise: number;
  cash_to_collect_paise: number;
  instructions: string[];
  delivery_note: string;
  address_house: string;
  address_floor: string;
  address_landmark: string;
  receiver_phone: string;
};

export type Rider = {
  id: string;
  store_id: string;
  name: string;
  phone: string;
  status: "AVAILABLE" | "ASSIGNED" | "DELIVERING" | "OFFLINE";
  current_order_id: string | null;
  lat: number;
  lng: number;
  updated_at: string;
};

export type StockLevel = { product_id: string; on_hand: number; reserved: number; available: number; updated_at: string };

export type HoldStats = { total: number; active: number; converted: number; released: number; stuck: number };

export type Hold = {
  id: string;
  order_id: string;
  store_id: string;
  status: string;
  expires_at: string | null;
  release_reason: string | null;
  trace_id: string | null;
  created_at: string;
  items: { product_id: string; qty: number }[];
};

export type StuckTask = {
  id: number;
  order_id: string;
  kind: string;
  attempts: number;
  last_error: string | null;
  next_attempt_at: string;
  created_at: string;
  order_status: string;
  trace_id: string | null;
};

export type DeadLetter = {
  id: number;
  consumer_group: string;
  original_topic: string;
  original_partition: number;
  original_offset: number;
  event_type: string | null;
  error: string;
  attempts: number;
  failed_at: string | null;
  value: string;
  trace_id: string | null;
  received_at: string;
};

export type OpsOrder = {
  id: string;
  status: string;
  total_paise: number;
  refunded_paise: number;
  store: { id: string; name: string };
  customer_name: string;
  cancel_reason: string | null;
  trace_id: string | null;
  created_at: string;
  updated_at: string;
};

export type User = { id: string; email: string; name: string; role: "customer" | "staff" };
