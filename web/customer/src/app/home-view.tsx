"use client";

import { ChevronRight } from "lucide-react";
import Link from "next/link";
import { NotServiceable } from "@/components/not-serviceable";
import { ProductCardSkeleton } from "@/components/product-card";
import { ProductRail } from "@/components/product-grid";
import { Skeleton } from "@/components/ui/skeleton";
import { tileVars } from "@/lib/format";
import { useLocation } from "@/lib/location";
import { useIsClient } from "@/lib/persisted";
import { useAllProducts, useCategories } from "@/lib/queries";
import type { Product } from "@/lib/types";

const promos = [
  { title: "Fresh fruit & veg", sub: "Picked this morning, at your door in minutes", emoji: "🥭🍌🥦", from: "#5a3cf0", to: "#9a3fd6", href: "/category/fruits-vegetables" },
  { title: "Dairy & breakfast", sub: "Milk, bread and eggs before the kettle boils", emoji: "🥛🍞🥚", from: "#ff6a3d", to: "#ff9b54", href: "/category/dairy-bread-eggs" },
  { title: "Midnight munchies", sub: "Chips, chocolate and cold drinks till late", emoji: "🍿🍫🥤", from: "#1f2a44", to: "#3c4a7a", href: "/category/snacks-munchies" },
];

export function HomeView() {
  const { location } = useLocation();
  const isClient = useIsClient();
  const categories = useCategories();
  const products = useAllProducts();

  if (isClient && location && !location.service.serviceable) return <NotServiceable />;

  const byCategory = new Map<string, Product[]>();
  for (const p of products.data ?? []) {
    const list = byCategory.get(p.category_id) ?? [];
    list.push(p);
    byCategory.set(p.category_id, list);
  }

  return (
    <div className="flex flex-col gap-8">
      <section className="no-scrollbar -mx-4 flex snap-x gap-3 overflow-x-auto px-4" aria-label="Featured">
        {promos.map((p) => (
          <Link
            key={p.title}
            href={p.href}
            className="relative flex min-h-36 w-[85%] shrink-0 snap-start flex-col justify-between overflow-hidden rounded-3xl p-5 text-white shadow-sm transition-transform hover:-translate-y-0.5 sm:w-[46%] lg:w-[32%]"
            style={{ background: `linear-gradient(135deg, ${p.from}, ${p.to})` }}
          >
            <div>
              <h2 className="text-xl font-extrabold">{p.title}</h2>
              <p className="mt-1 max-w-[70%] text-sm opacity-90">{p.sub}</p>
            </div>
            <span className="mt-3 inline-flex w-fit items-center gap-1 rounded-full bg-white/20 px-3 py-1 text-xs font-bold backdrop-blur">
              Order now <ChevronRight className="size-3.5" />
            </span>
            <span className="absolute -right-2 -bottom-3 text-6xl opacity-95 drop-shadow-lg" aria-hidden="true">
              {p.emoji}
            </span>
          </Link>
        ))}
      </section>

      <section aria-labelledby="cat-heading">
        <h2 id="cat-heading" className="mb-3 text-lg font-extrabold">
          Shop by category
        </h2>
        <div className="grid grid-cols-4 gap-x-3 gap-y-4 sm:grid-cols-6 lg:grid-cols-12">
          {categories.isLoading || !categories.data
            ? Array.from({ length: 12 }, (_, i) => <Skeleton key={i} className="aspect-square rounded-2xl" />)
            : categories.data.map((c) => (
                <Link key={c.id} href={`/category/${c.id}`} className="group flex flex-col items-center gap-1.5 text-center">
                  <span
                    className="tile flex aspect-square w-full items-center justify-center rounded-2xl text-3xl transition-transform group-hover:scale-105 sm:text-4xl"
                    style={tileVars(c.id)}
                    aria-hidden="true"
                  >
                    {c.emoji}
                  </span>
                  <span className="text-xs leading-tight font-semibold">{c.name}</span>
                </Link>
              ))}
        </div>
      </section>

      {products.isLoading || !categories.data ? (
        <section>
          <Skeleton className="mb-3 h-6 w-48" />
          <div className="flex gap-3 overflow-hidden">
            {Array.from({ length: 6 }, (_, i) => (
              <div key={i} className="w-44 shrink-0">
                <ProductCardSkeleton />
              </div>
            ))}
          </div>
        </section>
      ) : (
        categories.data.map((c) => {
          const list = byCategory.get(c.id);
          if (!list?.length) return null;
          return (
            <section key={c.id} aria-labelledby={`rail-${c.id}`}>
              <div className="mb-3 flex items-center justify-between">
                <h2 id={`rail-${c.id}`} className="text-lg font-extrabold">
                  {c.name}
                </h2>
                <Link href={`/category/${c.id}`} className="flex items-center text-sm font-semibold text-primary hover:underline">
                  See all <ChevronRight className="size-4" />
                </Link>
              </div>
              <ProductRail products={list.slice(0, 10)} />
            </section>
          );
        })
      )}
    </div>
  );
}
