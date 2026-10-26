"use client";

import { BadgePercent, ChevronRight, PackageCheck, Timer, Zap } from "lucide-react";
import Link from "next/link";
import { AddToCart } from "@/components/product-card";
import { ProductRail, useStockView } from "@/components/product-grid";
import { Skeleton } from "@/components/ui/skeleton";
import { discountPercent, rupees, tileVars } from "@/lib/format";
import { useCategories, useProduct, useSimilar } from "@/lib/queries";

const promises = [
  { icon: Timer, title: "Superfast delivery", text: "Get your order delivered to your doorstep at the earliest from dark stores near you." },
  { icon: BadgePercent, title: "Best prices & offers", text: "Best price destination with offers directly from the brands." },
  { icon: PackageCheck, title: "Wide assortment", text: "Choose from 140+ products across food, personal care, household and more." },
];

export function ProductView({ id }: { id: string }) {
  const product = useProduct(id);
  const similar = useSimilar(id);
  const categories = useCategories();
  const { availableOf, eta } = useStockView();

  if (product.isError) {
    return <p className="py-20 text-center text-muted-foreground">We couldn&apos;t find that product.</p>;
  }
  if (!product.data) {
    return (
      <div className="grid gap-8 md:grid-cols-2">
        <Skeleton className="aspect-square rounded-3xl" />
        <div className="flex flex-col gap-3">
          <Skeleton className="h-4 w-48" />
          <Skeleton className="h-8 w-3/4" />
          <Skeleton className="h-6 w-32" />
          <Skeleton className="h-11 w-36" />
        </div>
      </div>
    );
  }

  const p = product.data;
  const category = categories.data?.find((c) => c.id === p.category_id);
  const sub = category?.subcategories.find((s) => s.id === p.subcategory_id);
  const off = discountPercent(p.price_paise, p.mrp_paise);
  const available = availableOf(p.id);

  return (
    <div className="flex flex-col gap-10 pb-20 md:pb-0">
      <div className="grid gap-8 md:grid-cols-2">
        <div className="tile relative flex aspect-square items-center justify-center rounded-3xl border text-[9rem] md:sticky md:top-24 md:self-start" style={tileVars(p.category_id)}>
          <span aria-hidden="true">{p.emoji}</span>
          {off > 0 && (
            <span className="absolute top-0 left-5 rounded-b-lg bg-primary px-2.5 pt-1 pb-1.5 text-sm leading-tight font-bold text-primary-foreground">
              {off}% OFF
            </span>
          )}
        </div>

        <div className="flex flex-col gap-5">
          <nav aria-label="Breadcrumb" className="flex flex-wrap items-center gap-1 text-xs text-muted-foreground">
            <Link href="/" className="hover:text-foreground">
              Home
            </Link>
            {category && (
              <>
                <ChevronRight className="size-3" />
                <Link href={`/category/${category.id}`} className="hover:text-foreground">
                  {category.name}
                </Link>
              </>
            )}
            {category && sub && (
              <>
                <ChevronRight className="size-3" />
                <Link href={`/category/${category.id}?sub=${sub.id}`} className="hover:text-foreground">
                  {sub.name}
                </Link>
              </>
            )}
          </nav>

          <div>
            <h1 className="text-2xl leading-tight font-extrabold md:text-3xl">{p.name}</h1>
            {eta !== undefined && (
              <span className="mt-2 inline-flex items-center gap-1 rounded bg-muted px-2 py-0.5 text-xs font-bold tracking-wide text-muted-foreground uppercase">
                <Zap className="size-3.5 fill-current" /> {eta} mins
              </span>
            )}
            <Link href={`/search?q=${encodeURIComponent(p.brand)}`} className="mt-2 block text-sm font-semibold text-primary hover:underline">
              View all by {p.brand}
            </Link>
          </div>

          <div className="flex flex-wrap items-end justify-between gap-4 rounded-2xl border bg-card p-4">
            <div>
              <p className="text-sm text-muted-foreground">{p.unit}</p>
              <p className="flex items-baseline gap-2">
                <span className="text-2xl font-extrabold">{rupees(p.price_paise)}</span>
                {off > 0 && (
                  <>
                    <span className="text-sm text-muted-foreground">
                      MRP <span className="line-through">{rupees(p.mrp_paise)}</span>
                    </span>
                    <span className="rounded bg-success-soft px-1.5 py-0.5 text-xs font-bold text-success">{off}% OFF</span>
                  </>
                )}
              </p>
              <p className="text-xs text-muted-foreground">(Inclusive of all taxes)</p>
            </div>
            <div className="flex flex-col items-end gap-1">
              <AddToCart product={p} available={available} size="lg" />
              {available === 0 ? (
                <span className="text-xs font-semibold text-destructive">Out of stock at your store</span>
              ) : (
                <span className="text-xs text-muted-foreground">Max {p.max_per_order} per order</span>
              )}
            </div>
          </div>

          <section aria-labelledby="why-heading" className="rounded-2xl border bg-card p-4">
            <h2 id="why-heading" className="mb-3 font-extrabold">
              Why shop from Squirtle?
            </h2>
            <ul className="flex flex-col gap-3">
              {promises.map((x) => (
                <li key={x.title} className="flex gap-3">
                  <span className="flex size-10 shrink-0 items-center justify-center rounded-full bg-accent text-primary">
                    <x.icon className="size-5" />
                  </span>
                  <span>
                    <b className="block text-sm">{x.title}</b>
                    <span className="text-xs text-muted-foreground">{x.text}</span>
                  </span>
                </li>
              ))}
            </ul>
          </section>

          <section aria-labelledby="details-heading" className="rounded-2xl border bg-card p-4">
            <h2 id="details-heading" className="mb-3 font-extrabold">
              Product details
            </h2>
            <dl className="grid grid-cols-[8rem_1fr] gap-x-4 gap-y-2 text-sm">
              {(p.highlights ?? []).map((h) => (
                <div key={h.label} className="contents">
                  <dt className="text-muted-foreground">{h.label}</dt>
                  <dd className="font-medium">{h.value}</dd>
                </div>
              ))}
            </dl>
            {p.description && <p className="mt-4 text-sm leading-6 text-muted-foreground">{p.description}</p>}
          </section>
        </div>
      </div>

      {(similar.data?.length ?? 0) > 0 && (
        <section aria-labelledby="similar-heading">
          <h2 id="similar-heading" className="mb-3 text-lg font-extrabold">
            Similar products
          </h2>
          <ProductRail products={similar.data!} />
        </section>
      )}

      <div className="fixed inset-x-0 bottom-0 z-30 flex items-center justify-between gap-3 border-t bg-background/95 p-3 backdrop-blur md:hidden">
        <span className="leading-tight">
          <span className="block text-xs text-muted-foreground">{p.unit}</span>
          <b>{rupees(p.price_paise)}</b>
        </span>
        <AddToCart product={p} available={available} size="lg" />
      </div>
    </div>
  );
}
