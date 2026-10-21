"use client";

import Link from "next/link";
import { NotServiceable } from "@/components/not-serviceable";
import { ProductGrid } from "@/components/product-grid";
import { Skeleton } from "@/components/ui/skeleton";
import { useLocation } from "@/lib/location";
import { useIsClient } from "@/lib/persisted";
import { useCategories, useCategoryProducts } from "@/lib/queries";
import { cn } from "@/lib/utils";

export function CategoryView({ id }: { id: string }) {
  const { location } = useLocation();
  const isClient = useIsClient();
  const categories = useCategories();
  const products = useCategoryProducts(id);
  const category = categories.data?.find((c) => c.id === id);

  if (isClient && location && !location.service.serviceable) return <NotServiceable />;

  return (
    <div className="grid gap-6 md:grid-cols-[13rem_1fr]">
      <nav aria-label="Categories" className="no-scrollbar -mx-4 flex gap-2 overflow-x-auto px-4 md:mx-0 md:flex-col md:overflow-visible md:px-0">
        {(categories.data ?? []).map((c) => (
          <Link
            key={c.id}
            href={`/category/${c.id}`}
            aria-current={c.id === id ? "page" : undefined}
            className={cn(
              "flex shrink-0 items-center gap-2 rounded-xl px-3 py-2 text-sm font-medium transition-colors hover:bg-muted",
              c.id === id && "bg-accent font-bold text-accent-foreground",
            )}
          >
            <span aria-hidden="true">{c.emoji}</span>
            {c.name}
          </Link>
        ))}
      </nav>
      <section aria-labelledby="cat-title">
        <h1 id="cat-title" className="mb-4 text-2xl font-extrabold">
          {category ? category.name : <Skeleton className="h-8 w-56" />}
        </h1>
        {products.isError ? (
          <p className="text-muted-foreground">Couldn&apos;t load this category.</p>
        ) : products.data && products.data.length === 0 ? (
          <p className="text-muted-foreground">Nothing here yet.</p>
        ) : (
          <ProductGrid products={products.data} loading={products.isLoading} className="lg:grid-cols-4 xl:grid-cols-5" />
        )}
      </section>
    </div>
  );
}
