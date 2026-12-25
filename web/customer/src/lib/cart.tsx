"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { api, ApiError } from "./api";
import { useAuth } from "./auth";
import { useLocation } from "./location";
import type { Product } from "./types";

export type CartLine = {
  product_id: string;
  name: string;
  unit: string;
  emoji: string;
  price_paise: number;
  mrp_paise: number;
  qty: number;
  available: number;
  max_per_order: number;
  line_total_paise: number;
};

export type Cart = {
  store_id: string;
  items: CartLine[];
  item_count: number;
  subtotal_paise: number;
  mrp_total_paise: number;
};

const emptyCart = (storeId: string): Cart => ({
  store_id: storeId,
  items: [],
  item_count: 0,
  subtotal_paise: 0,
  mrp_total_paise: 0,
});

function recompute(cart: Cart): Cart {
  const items = cart.items.filter((l) => l.qty > 0).map((l) => ({ ...l, line_total_paise: l.qty * l.price_paise }));
  return {
    ...cart,
    items,
    item_count: items.reduce((n, l) => n + l.qty, 0),
    subtotal_paise: items.reduce((n, l) => n + l.line_total_paise, 0),
    mrp_total_paise: items.reduce((n, l) => n + l.qty * l.mrp_paise, 0),
  };
}

export type CartProduct = Pick<Product, "id" | "name" | "unit" | "emoji" | "price_paise" | "mrp_paise"> & { max_per_order?: number };

type CartContextValue = {
  cart: Cart | null;
  isLoading: boolean;
  qtyOf: (productId: string) => number;
  setQty: (product: CartProduct, qty: number) => void;
  clear: () => Promise<void>;
  open: boolean;
  setOpen: (open: boolean) => void;
};

const CartContext = createContext<CartContextValue | null>(null);

export function CartProvider({ children }: { children: ReactNode }) {
  const { user, openLogin } = useAuth();
  const { storeId } = useLocation();
  const qc = useQueryClient();
  const [open, setOpen] = useState(false);
  const key = useMemo(() => ["cart", user?.id ?? null, storeId] as const, [user?.id, storeId]);

  const query = useQuery({
    queryKey: key,
    queryFn: () => api<Cart>(`/v1/cart?store_id=${storeId}`),
    enabled: !!user && !!storeId,
    meta: { silent: true },
  });

  // While more clicks wait for their answer, the server's cart is out of date.
  const isLastClick = () => qc.isMutating({ mutationKey: ["cart"] }) === 1;
  const { mutate } = useMutation({
    mutationKey: ["cart"],
    scope: { id: "cart" }, // one at a time, so the last click is also the last to reach the server
    mutationFn: ({ productId, qty }: { productId: string; qty: number; product: CartProduct }) =>
      api<Cart>(`/v1/cart/items/${encodeURIComponent(productId)}?store_id=${storeId}`, { method: "PUT", json: { qty } }),
    meta: { silent: true },
    // Optimistic update: the stepper moves immediately, the server confirms.
    onMutate: async ({ productId, qty, product }) => {
      await qc.cancelQueries({ queryKey: key });
      const previous = qc.getQueryData<Cart>(key);
      const base = previous ?? emptyCart(storeId ?? "");
      const exists = base.items.some((l) => l.product_id === productId);
      const items = exists
        ? base.items.map((l) => (l.product_id === productId ? { ...l, qty } : l))
        : [
            ...base.items,
            {
              product_id: productId,
              name: product.name,
              unit: product.unit,
              emoji: product.emoji,
              price_paise: product.price_paise,
              mrp_paise: product.mrp_paise,
              qty,
              available: qty,
              max_per_order: product.max_per_order ?? 20,
              line_total_paise: qty * product.price_paise,
            },
          ];
      qc.setQueryData<Cart>(key, recompute({ ...base, items }));
      return { previous };
    },
    onError: (err, vars, ctx) => {
      if (isLastClick()) {
        qc.setQueryData(key, ctx?.previous);
        qc.invalidateQueries({ queryKey: key });
      }
      if (err instanceof ApiError && err.kind === "max-per-order") {
        toast.info(`You can add at most ${err.problem.max_per_order} of ${vars.product.name} per order`);
      } else if (err instanceof ApiError && err.kind === "insufficient-stock") {
        const avail = Number(err.problem.available ?? 0);
        toast.warning(avail > 0 ? `Only ${avail} left of ${vars.product.name}` : `${vars.product.name} just sold out`);
        qc.invalidateQueries({ queryKey: ["stock", storeId] });
      } else {
        toast.error(err instanceof Error ? err.message : "Couldn't update your cart");
      }
    },
    onSuccess: (cart) => {
      if (isLastClick()) qc.setQueryData(key, cart);
    },
  });

  const cart = query.data ?? null;
  const qtyOf = useCallback((id: string) => cart?.items.find((l) => l.product_id === id)?.qty ?? 0, [cart]);

  const setQty = useCallback<CartContextValue["setQty"]>(
    (product, qty) => {
      const run = () => mutate({ productId: product.id, qty: Math.max(0, qty), product });
      if (!user) {
        openLogin(run);
        return;
      }
      run();
    },
    [mutate, user, openLogin],
  );

  const clear = useCallback(async () => {
    if (!storeId || !user) return;
    await api(`/v1/cart?store_id=${storeId}`, { method: "DELETE" });
    qc.setQueryData(key, emptyCart(storeId));
  }, [qc, key, storeId, user]);

  const value = useMemo(
    () => ({ cart, isLoading: query.isLoading, qtyOf, setQty, clear, open, setOpen }),
    [cart, query.isLoading, qtyOf, setQty, clear, open],
  );
  return <CartContext.Provider value={value}>{children}</CartContext.Provider>;
}

export function useCart(): CartContextValue {
  const ctx = useContext(CartContext);
  if (!ctx) throw new Error("useCart outside CartProvider");
  return ctx;
}
