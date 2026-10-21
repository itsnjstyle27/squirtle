"use client";

import { useQuery } from "@tanstack/react-query";
import { api } from "./api";
import type { Category, Product, Store } from "./types";

export function useCategories() {
  return useQuery({
    queryKey: ["categories"],
    queryFn: () => api<{ categories: Category[] }>("/v1/categories").then((r) => r.categories),
    staleTime: 5 * 60_000,
  });
}

/** Every active product, in category order (148 rows: one request is fine). */
export function useAllProducts() {
  return useQuery({
    queryKey: ["products", "all"],
    queryFn: () => api<{ products: Product[] }>("/v1/products").then((r) => r.products),
    staleTime: 5 * 60_000,
  });
}

export function useCategoryProducts(categoryId: string) {
  return useQuery({
    queryKey: ["products", "category", categoryId],
    queryFn: () =>
      api<{ products: Product[] }>(`/v1/products?category=${encodeURIComponent(categoryId)}`).then((r) => r.products),
    staleTime: 5 * 60_000,
  });
}

export function useSearch(q: string) {
  const term = q.trim();
  return useQuery({
    queryKey: ["products", "search", term],
    queryFn: () => api<{ products: Product[] }>(`/v1/products?q=${encodeURIComponent(term)}`).then((r) => r.products),
    enabled: term.length > 0,
    staleTime: 60_000,
    placeholderData: (prev) => prev,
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
