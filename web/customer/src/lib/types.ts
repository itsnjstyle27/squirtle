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
