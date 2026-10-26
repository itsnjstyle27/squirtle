"use client";

import { ChevronRight } from "lucide-react";
import Link from "next/link";
import type { ReactNode } from "react";
import { NotServiceable } from "@/components/not-serviceable";
import { ProductCardSkeleton } from "@/components/product-card";
import { ProductRail } from "@/components/product-grid";
import { Skeleton } from "@/components/ui/skeleton";
import { useAuth } from "@/lib/auth";
import { tileVars } from "@/lib/format";
import { useLocation } from "@/lib/location";
import { useIsClient } from "@/lib/persisted";
import { useAllProducts, useBestsellers, useCatalog, useMyOrders, useProductsByIds } from "@/lib/queries";
import type { Product } from "@/lib/types";

const promos = [
  { title: "Fresh fruit & veg", sub: "Picked this morning, at your door in minutes", emoji: "🥭🍌🥦", from: "#5a3cf0", to: "#9a3fd6", href: "/category/fruits-vegetables" },
  { title: "Dairy & breakfast", sub: "Milk, bread and eggs before the kettle boils", emoji: "🥛🍞🥚", from: "#ff6a3d", to: "#ff9b54", href: "/category/dairy-bread-eggs" },
  { title: "Midnight munchies", sub: "Chips, chocolate and cold drinks till late", emoji: "🍿🍫🥤", from: "#1f2a44", to: "#3c4a7a", href: "/category/snacks-munchies" },
  { title: "Flat ₹50 off", sub: "Use FLAT50 on orders of ₹499 or more", emoji: "🎟️🛒", from: "#0f7a63", to: "#2fb58e", href: "/category/atta-rice-dal" },
];

const railCategories = ["dairy-bread-eggs", "fruits-vegetables", "snacks-munchies", "cold-drinks-juices", "sweet-tooth"];

export function HomeView() {
  const { location } = useLocation();
  const isClient = useIsClient();
  const catalog = useCatalog();
  const products = useAllProducts();
  const bestsellers = useBestsellers();
  const again = useOrderAgain();

  if (isClient && location && !location.service.serviceable) return <NotServiceable />;

  const byCategory = new Map<string, Product[]>();
  for (const p of products.data ?? []) {
    const list = byCategory.get(p.category_id) ?? [];
    list.push(p);
    byCategory.set(p.category_id, list);
  }
  const categories = new Map((catalog.data?.categories ?? []).map((c) => [c.id, c]));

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

      {again.products.length > 0 && (
        <Rail title="Order again" subtitle="From your past orders" products={again.products} />
      )}

      {!catalog.data
        ? Array.from({ length: 2 }, (_, i) => (
            <section key={i}>
              <Skeleton className="mb-3 h-6 w-48" />
              <div className="grid grid-cols-4 gap-3 sm:grid-cols-6 lg:grid-cols-8">
                {Array.from({ length: 8 }, (_, j) => (
                  <Skeleton key={j} className="aspect-square rounded-2xl" />
                ))}
              </div>
            </section>
          ))
        : catalog.data.sections.map((section) => (
            <section key={section.name} aria-label={section.name}>
              <h2 className="mb-3 text-lg font-extrabold">{section.name}</h2>
              <div className="grid grid-cols-4 gap-x-3 gap-y-4 sm:grid-cols-6 lg:grid-cols-8">
                {section.category_ids
                  .map((id) => categories.get(id))
                  .flatMap((c) => (c ? [c] : []))
                  .map((c) => (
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
          ))}

      {bestsellers.data && bestsellers.data.length > 0 && <Rail title="Bestsellers" subtitle="What Bengaluru is ordering" products={bestsellers.data} />}

      {products.isLoading || !catalog.data ? (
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
        railCategories.map((id) => {
          const c = categories.get(id);
          const list = byCategory.get(id);
          if (!c || !list?.length) return null;
          return (
            <Rail
              key={id}
              title={c.name}
              products={list.slice(0, 12)}
              action={
                <Link href={`/category/${c.id}`} className="flex items-center text-sm font-semibold text-primary hover:underline">
                  See all <ChevronRight className="size-4" />
                </Link>
              }
            />
          );
        })
      )}
    </div>
  );
}

function Rail({ title, subtitle, products, action }: { title: string; subtitle?: string; products: Product[]; action?: ReactNode }) {
  const id = `rail-${title.toLowerCase().replace(/[^a-z]+/g, "-")}`;
  return (
    <section aria-labelledby={id}>
      <div className="mb-3 flex items-end justify-between gap-2">
        <div>
          <h2 id={id} className="text-lg font-extrabold">
            {title}
          </h2>
          {subtitle && <p className="text-xs text-muted-foreground">{subtitle}</p>}
        </div>
        {action}
      </div>
      <ProductRail products={products} />
    </section>
  );
}

/** Products from the customer's delivered orders, most recent first. */
function useOrderAgain() {
  const { user } = useAuth();
  const orders = useMyOrders();
  const ids: string[] = [];
  for (const o of orders.data ?? []) {
    if (o.status !== "DELIVERED") continue;
    for (const l of o.items ?? []) if (!ids.includes(l.product_id)) ids.push(l.product_id);
  }
  const products = useProductsByIds(user ? ids.slice(0, 16) : []);
  const byId = new Map((products.data ?? []).map((p) => [p.id, p]));
  return { products: ids.flatMap((id) => (byId.get(id)?.active ? [byId.get(id)!] : [])) };
}
