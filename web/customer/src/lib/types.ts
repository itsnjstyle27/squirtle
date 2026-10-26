export type Subcategory = {
  id: string;
  category_id: string;
  name: string;
  emoji: string;
  product_count: number;
};

export type Category = {
  id: string;
  name: string;
  emoji: string;
  section: string;
  product_count: number;
  subcategories: Subcategory[];
};

export type Section = { name: string; category_ids: string[] };

export type Highlight = { label: string; value: string };

export type Product = {
  id: string;
  category_id: string;
  subcategory_id: string;
  name: string;
  brand: string;
  unit: string;
  price_paise: number;
  mrp_paise: number;
  emoji: string;
  active: boolean;
  max_per_order: number;
  bestseller: boolean;
  /** Only on GET /v1/products/{id}. */
  description?: string;
  highlights?: Highlight[];
};

export type ProductSort = "relevance" | "price_asc" | "price_desc" | "discount" | "name";

export type Suggestion = {
  kind: "product" | "category" | "subcategory";
  id: string;
  name: string;
  emoji: string;
  category_id: string;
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
  house: string;
  floor: string;
  landmark: string;
  receiver_name: string;
  receiver_phone: string;
};

export type AddressInput = Omit<Address, "id">;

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

export type PaymentMethod = "online" | "cod";

export type OrderLine = {
  product_id: string;
  name: string;
  unit: string;
  emoji: string;
  unit_price_paise: number;
  qty: number;
  picked_qty: number | null;
};

export type Issue = {
  product_id: string;
  qty: number;
  kind: string;
  note: string;
  refund_paise: number;
  at: string;
};

export type Rating = { stars: number; rider_stars: number | null; comment: string; at: string };

export type Order = {
  id: string;
  user_id: string;
  customer_name: string;
  store: { id: string; name: string; lat: number; lng: number };
  address: {
    label: string;
    line: string;
    lat: number;
    lng: number;
    house?: string;
    floor?: string;
    landmark?: string;
    receiver_name?: string;
    receiver_phone?: string;
  };
  status: OrderStatus;
  subtotal_paise: number;
  mrp_total_paise: number;
  delivery_fee_paise: number;
  handling_fee_paise: number;
  small_cart_fee_paise: number;
  late_night_fee_paise: number;
  coupon_code: string | null;
  coupon_discount_paise: number;
  item_discount_paise: number;
  tip_paise: number;
  total_paise: number;
  refunded_paise: number;
  payment_method: PaymentMethod;
  amount_to_collect_paise: number;
  instructions: string[];
  delivery_note: string;
  payment_intent_id: string | null;
  payment_due_at: string | null;
  eta_minutes: number;
  rider: { id: string; name: string; phone: string } | null;
  /** 4-digit code to read out to the rider at the door; set once a rider is assigned. */
  delivery_code: string | null;
  cancel_reason: string | null;
  trace_id: string | null;
  rating: Rating | null;
  issues?: Issue[];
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

/** The server's price breakdown (POST /v1/orders/quote). */
export type Bill = {
  item_total_paise: number;
  mrp_total_paise: number;
  delivery_fee_paise: number;
  handling_fee_paise: number;
  small_cart_fee_paise: number;
  late_night_fee_paise: number;
  coupon_code?: string;
  coupon_discount_paise: number;
  item_discount_paise: number;
  tip_paise: number;
  total_paise: number;
  savings_paise: number;
  free_delivery_gap_paise: number;
  small_cart_gap_paise: number;
};

export type Offer = {
  code: string;
  title: string;
  description: string;
  kind: "flat" | "percent" | "free_delivery";
  min_item_total_paise: number;
  first_order_only: boolean;
  applicable: boolean;
  reason?: string;
  saving_paise: number;
};

export type Quote = { bill: Bill; offers: Offer[]; coupon_error: string | null };

export type Option = { id: string; label: string };

export type CheckoutOptions = {
  tip_choices_paise: number[];
  max_tip_paise: number;
  instructions: Option[];
  issue_kinds: Option[];
  max_delivery_note: number;
  payment_methods: Option[];
  fees: {
    free_delivery_above_paise: number;
    delivery_fee_paise: number;
    handling_fee_paise: number;
    small_cart_below_paise: number;
    small_cart_fee_paise: number;
    late_night_fee_paise: number;
    late_night_from_hour: number;
    late_night_to_hour: number;
  };
};
