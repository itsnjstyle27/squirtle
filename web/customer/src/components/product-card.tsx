"use client";

import { Minus, Plus, Zap } from "lucide-react";
import Link from "next/link";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useCart, type CartProduct } from "@/lib/cart";
import { discountPercent, rupees, tileVars } from "@/lib/format";
import type { Product } from "@/lib/types";
import { cn } from "@/lib/utils";

const LOW_STOCK = 5;

type Props = {
  product: Product;
  /** undefined while stock is loading or when no store serves the location */
  available?: number;
  eta?: number;
  className?: string;
};

export function ProductCard({ product, available, eta, className }: Props) {
  const off = discountPercent(product.price_paise, product.mrp_paise);
  const soldOut = available === 0;
  const low = available !== undefined && available > 0 && available <= LOW_STOCK;

  return (
    <article
      className={cn(
        "group relative flex flex-col rounded-2xl border bg-card p-2.5 shadow-xs transition-shadow hover:shadow-md",
        soldOut && "opacity-70",
        className,
      )}
      aria-label={product.name}
    >
      <Link
        href={`/product/${product.id}`}
        className="tile relative flex aspect-square items-center justify-center rounded-xl text-5xl transition-transform duration-300 group-hover:scale-[1.02] sm:text-6xl"
        style={tileVars(product.category_id)}
        aria-label={`View ${product.name}`}
      >
        <span aria-hidden="true">{product.emoji}</span>
        {off > 0 && (
          <span className="absolute top-0 left-2 rounded-b-md bg-primary px-1.5 pt-0.5 pb-1 text-[10px] leading-tight font-bold text-primary-foreground">
            {off}%
            <br />
            OFF
          </span>
        )}
        {product.bestseller && !soldOut && (
          <span className="absolute top-2 right-2 rounded-full bg-background/90 px-1.5 py-0.5 text-[10px] font-bold text-foreground shadow-sm">Bestseller</span>
        )}
        {soldOut && (
          <span className="absolute inset-x-2 bottom-2 rounded-md bg-foreground/80 py-1 text-center text-xs font-semibold text-background">
            Out of stock
          </span>
        )}
        {low && (
          <span className="absolute right-2 bottom-2 rounded-full bg-fizz px-2 py-0.5 text-[11px] font-semibold text-fizz-foreground shadow-sm">
            Only {available} left
          </span>
        )}
      </Link>

      {eta !== undefined && (
        <span className="mt-2 inline-flex w-fit items-center gap-0.5 rounded bg-muted px-1.5 py-0.5 text-[10px] font-bold tracking-wide text-muted-foreground uppercase">
          <Zap className="size-3 fill-current" aria-hidden="true" />
          {eta} mins
        </span>
      )}
      <Link href={`/product/${product.id}`} className="mt-1.5 line-clamp-2 min-h-10 text-sm leading-5 font-semibold hover:underline">
        <h3>{product.name}</h3>
      </Link>
      <p className="text-xs text-muted-foreground">
        {product.unit} · {product.brand}
      </p>

      <div className="mt-auto flex items-end justify-between gap-2 pt-3">
        <div className="leading-tight">
          <div className="text-sm font-bold">{rupees(product.price_paise)}</div>
          {off > 0 && <div className="text-xs text-muted-foreground line-through">{rupees(product.mrp_paise)}</div>}
        </div>
        <AddToCart product={product} available={available} />
      </div>
    </article>
  );
}

/** ADD button that becomes a stepper. Respects live stock and the per-order limit. */
export function AddToCart({ product, available, size = "sm" }: { product: CartProduct; available?: number; size?: "sm" | "lg" }) {
  const { qtyOf, setQty } = useCart();
  const qty = qtyOf(product.id);
  const disabled = available === undefined || available === 0;
  const limit = Math.min(available ?? 0, product.max_per_order ?? 20);
  const atMax = available !== undefined && qty >= limit;
  const big = size === "lg";

  if (qty === 0) {
    return (
      <Button
        variant="outline"
        size={big ? "lg" : "sm"}
        disabled={disabled}
        onClick={() => setQty(product, 1)}
        className={cn("border-primary/60 font-bold text-primary hover:bg-accent hover:text-primary", big ? "h-11 min-w-32 text-base" : "h-8 min-w-16")}
        aria-label={`Add ${product.name} to cart`}
      >
        ADD
      </Button>
    );
  }
  return (
    <div className={cn("flex items-center justify-between rounded-lg bg-primary text-primary-foreground shadow-sm", big ? "h-11 min-w-32" : "h-8 min-w-16")}>
      <button
        type="button"
        className={cn("flex h-full items-center justify-center rounded-l-lg hover:bg-white/15", big ? "w-10" : "w-7")}
        onClick={() => setQty(product, qty - 1)}
        aria-label={`Remove one ${product.name}`}
      >
        <Minus className="size-3.5" />
      </button>
      <span className="min-w-4 text-center text-sm font-bold tabular-nums" aria-live="polite">
        {qty}
      </span>
      <button
        type="button"
        className={cn("flex h-full items-center justify-center rounded-r-lg hover:bg-white/15 aria-disabled:opacity-40", big ? "w-10" : "w-7")}
        onClick={() => {
          if (atMax) {
            toast.info(
              available !== undefined && qty >= available
                ? `Only ${available} of ${product.name} in stock`
                : `You can add at most ${product.max_per_order} of ${product.name} per order`,
            );
            return;
          }
          setQty(product, qty + 1);
        }}
        aria-disabled={atMax}
        aria-label={`Add one more ${product.name}`}
      >
        <Plus className="size-3.5" />
      </button>
    </div>
  );
}

export function ProductCardSkeleton() {
  return (
    <div className="flex flex-col rounded-2xl border bg-card p-2.5">
      <Skeleton className="aspect-square rounded-xl" />
      <Skeleton className="mt-3 h-3 w-12" />
      <Skeleton className="mt-2 h-4 w-full" />
      <Skeleton className="mt-1 h-3 w-2/3" />
      <div className="mt-4 flex items-center justify-between">
        <Skeleton className="h-5 w-12" />
        <Skeleton className="h-8 w-16" />
      </div>
    </div>
  );
}
