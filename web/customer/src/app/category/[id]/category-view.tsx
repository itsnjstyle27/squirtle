"use client";

import Link from "next/link";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { NotServiceable } from "@/components/not-serviceable";
import { ProductGrid } from "@/components/product-grid";
import { Skeleton } from "@/components/ui/skeleton";
import { tileVars } from "@/lib/format";
import { useLocation } from "@/lib/location";
import { useIsClient } from "@/lib/persisted";
import { useCategories, useCategoryProducts } from "@/lib/queries";
import type { ProductSort } from "@/lib/types";
import { cn } from "@/lib/utils";

export const SORTS: { id: ProductSort; label: string }[] = [
  { id: "relevance", label: "Relevance" },
  { id: "price_asc", label: "Price (low to high)" },
  { id: "price_desc", label: "Price (high to low)" },
  { id: "discount", label: "Discount" },
  { id: "name", label: "Name (A to Z)" },
];

export function CategoryView({ id }: { id: string }) {
  const { location } = useLocation();
  const isClient = useIsClient();
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const sub = params.get("sub");
  const sort = (params.get("sort") as ProductSort | null) ?? "relevance";
  const categories = useCategories();
  const products = useCategoryProducts(id, sub, sort);
  const category = categories.data?.find((c) => c.id === id);
  const current = category?.subcategories.find((s) => s.id === sub);

  const setParam = (key: string, value: string | null) => {
    const next = new URLSearchParams(params);
    if (value) next.set(key, value);
    else next.delete(key);
    router.replace(`${pathname}${next.size ? `?${next}` : ""}`, { scroll: false });
  };

  if (isClient && location && !location.service.serviceable) return <NotServiceable />;

  return (
    <div className="flex flex-col gap-4">
      <nav aria-label="Categories" className="no-scrollbar -mx-4 flex gap-2 overflow-x-auto px-4">
        {(categories.data ?? []).map((c) => (
          <Link
            key={c.id}
            href={`/category/${c.id}`}
            aria-current={c.id === id ? "page" : undefined}
            className={cn(
              "flex shrink-0 items-center gap-1.5 rounded-full border px-3 py-1.5 text-sm font-medium transition-colors hover:bg-muted",
              c.id === id && "border-primary bg-accent font-bold text-accent-foreground",
            )}
          >
            <span aria-hidden="true">{c.emoji}</span>
            {c.name}
          </Link>
        ))}
      </nav>

      <div className="grid grid-cols-[5.5rem_1fr] gap-3 md:grid-cols-[13rem_1fr] md:gap-6">
        <nav aria-label="Subcategories" className="sticky top-32 flex flex-col gap-1 self-start border-r pr-2 md:top-24 md:pr-3">
          {category ? (
            [{ id: null, name: `All ${category.name}`, emoji: category.emoji }, ...category.subcategories].map((s) => {
              const active = (s.id ?? null) === (sub ?? null);
              return (
                <button
                  key={s.id ?? "all"}
                  type="button"
                  onClick={() => setParam("sub", s.id)}
                  aria-current={active ? "true" : undefined}
                  className={cn(
                    "relative flex flex-col items-center gap-1 rounded-xl px-1 py-2 text-center text-[11px] leading-tight font-medium transition-colors hover:bg-muted md:flex-row md:gap-3 md:px-2 md:text-left md:text-sm",
                    active && "bg-accent font-bold text-accent-foreground",
                  )}
                >
                  {active && <span className="absolute top-2 right-0 bottom-2 w-1 rounded-l bg-primary md:-right-3" aria-hidden="true" />}
                  <span className="tile flex size-12 shrink-0 items-center justify-center rounded-full text-2xl" style={tileVars(id)} aria-hidden="true">
                    {s.emoji}
                  </span>
                  <span>{s.name}</span>
                </button>
              );
            })
          ) : (
            Array.from({ length: 5 }, (_, i) => <Skeleton key={i} className="h-16 rounded-xl" />)
          )}
        </nav>

        <section aria-labelledby="cat-title" className="min-w-0">
          <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
            <h1 id="cat-title" className="text-xl font-extrabold md:text-2xl">
              {category ? `Buy ${current?.name ?? category.name} online` : <Skeleton className="h-8 w-56" />}
            </h1>
            <label className="flex items-center gap-2 text-sm">
              <span className="text-muted-foreground">Sort by</span>
              <select
                value={sort}
                onChange={(e) => setParam("sort", e.target.value === "relevance" ? null : e.target.value)}
                className="h-9 rounded-lg border bg-card px-2 text-sm font-medium"
              >
                {SORTS.map((s) => (
                  <option key={s.id} value={s.id}>
                    {s.label}
                  </option>
                ))}
              </select>
            </label>
          </div>
          {products.isError ? (
            <p className="text-muted-foreground">Couldn&apos;t load this category.</p>
          ) : products.data && products.data.length === 0 ? (
            <p className="text-muted-foreground">Nothing here yet.</p>
          ) : (
            <ProductGrid products={products.data} loading={products.isLoading} className="grid-cols-2 sm:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5" />
          )}
        </section>
      </div>
    </div>
  );
}
