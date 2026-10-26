"use client";

import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { api } from "./api";
import { useAuth } from "./auth";
import type { Category, CheckoutOptions, Order, Product, ProductSort, Quote, Section, Store, Suggestion } from "./types";

type CatalogTree = { categories: Category[]; sections: Section[] };

/** Categories (with subcategories) and the home-page sections. */
export function useCatalog() {
  return useQuery({
    queryKey: ["categories"],
    queryFn: () => api<CatalogTree>("/v1/categories"),
    staleTime: 5 * 60_000,
  });
}

export function useCategories() {
  const q = useCatalog();
  return { ...q, data: q.data?.categories };
}

/** Every active product, in category order (148 rows: one request is fine). */
export function useAllProducts() {
  return useQuery({
    queryKey: ["products", "all"],
    queryFn: () => api<{ products: Product[] }>("/v1/products").then((r) => r.products),
    staleTime: 5 * 60_000,
  });
}

export function useBestsellers() {
  return useQuery({
    queryKey: ["products", "bestsellers"],
    queryFn: () => api<{ products: Product[] }>("/v1/products?bestseller=true&limit=30").then((r) => r.products),
    staleTime: 5 * 60_000,
  });
}

export function useCategoryProducts(categoryId: string, subcategoryId: string | null, sort: ProductSort) {
  const params = new URLSearchParams({ category: categoryId, sort });
  if (subcategoryId) params.set("subcategory", subcategoryId);
  return useQuery({
    queryKey: ["products", "category", categoryId, subcategoryId, sort],
    queryFn: () => api<{ products: Product[] }>(`/v1/products?${params}`).then((r) => r.products),
    staleTime: 5 * 60_000,
    placeholderData: keepPreviousData,
  });
}

export function useProduct(id: string) {
  return useQuery({
    queryKey: ["product", id],
    queryFn: () => api<Product>(`/v1/products/${encodeURIComponent(id)}`),
    staleTime: 5 * 60_000,
  });
}

export function useSimilar(id: string) {
  return useQuery({
    queryKey: ["product", id, "similar"],
    queryFn: () => api<{ products: Product[] }>(`/v1/products/${encodeURIComponent(id)}/similar`).then((r) => r.products),
    staleTime: 5 * 60_000,
  });
}

export function useSearch(q: string, sort: ProductSort = "relevance") {
  const term = q.trim();
  return useQuery({
    queryKey: ["products", "search", term, sort],
    queryFn: () => api<{ products: Product[] }>(`/v1/products?q=${encodeURIComponent(term)}&sort=${sort}`).then((r) => r.products),
    enabled: term.length > 0,
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  });
}

/** Search-as-you-type. An empty term returns trending searches. */
export function useSuggest(q: string) {
  const term = q.trim();
  return useQuery({
    queryKey: ["suggest", term],
    queryFn: () => api<{ suggestions: Suggestion[]; trending: string[] }>(`/v1/search/suggest?q=${encodeURIComponent(term)}`),
    staleTime: 60_000,
    placeholderData: keepPreviousData,
  });
}

export function useProductsByIds(ids: string[]) {
  const key = [...ids].sort().join(",");
  return useQuery({
    queryKey: ["products", "ids", key],
    queryFn: () => api<{ products: Product[] }>(`/v1/products?ids=${encodeURIComponent(key)}`).then((r) => r.products),
    enabled: ids.length > 0,
    staleTime: 5 * 60_000,
  });
}

export function useStores() {
  return useQuery({
    queryKey: ["stores"],
    queryFn: () => api<{ stores: Store[] }>("/v1/stores").then((r) => r.stores),
    staleTime: 30 * 60_000,
  });
}

/**
 * Live availability for every product at the store, refreshed every 15s.
 * Inventory owns stock; catalog owns names and prices. The UI joins them.
 */
export function useStock(storeId: string | null) {
  return useQuery({
    queryKey: ["stock", storeId],
    queryFn: () =>
      api<{ items: { product_id: string; available: number }[] }>(`/v1/stores/${storeId}/stock`).then((r) => {
        const m = new Map<string, number>();
        for (const it of r.items) m.set(it.product_id, it.available);
        return m;
      }),
    enabled: !!storeId,
    refetchInterval: 15_000,
    staleTime: 5_000,
  });
}

export function useMyOrders() {
  const { user } = useAuth();
  return useQuery({
    queryKey: ["orders", user?.id],
    queryFn: () => api<{ orders: Order[] }>("/v1/orders").then((r) => r.orders),
    enabled: !!user,
  });
}

export function useCheckoutOptions() {
  const { user } = useAuth();
  return useQuery({
    queryKey: ["checkout-options"],
    queryFn: () => api<CheckoutOptions>("/v1/checkout/options"),
    enabled: !!user,
    staleTime: 30 * 60_000,
  });
}

/**
 * The server's bill for a cart. The order service is the only place prices
 * and fees are computed; the cart page shows exactly what will be charged.
 */
export function useQuote(items: { product_id: string; qty: number }[], couponCode: string, tipPaise: number) {
  const { user } = useAuth();
  const lines = items.filter((l) => l.qty > 0).map((l) => ({ product_id: l.product_id, qty: l.qty }));
  return useQuery({
    queryKey: ["quote", lines, couponCode, tipPaise],
    queryFn: () => api<Quote>("/v1/orders/quote", { method: "POST", json: { items: lines, coupon_code: couponCode, tip_paise: tipPaise } }),
    enabled: !!user && lines.length > 0,
    placeholderData: keepPreviousData,
    meta: { silent: true },
    staleTime: 10_000,
  });
}
