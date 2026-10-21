"use client";

import { ProductCard, ProductCardSkeleton } from "@/components/product-card";
import { useLocation } from "@/lib/location";
import { useStock } from "@/lib/queries";
import type { Product } from "@/lib/types";
import { cn } from "@/lib/utils";

/** Joins catalog products with live inventory for the chosen store. */
export function useStockView() {
  const { storeId, location } = useLocation();
  const stock = useStock(storeId);
  return {
    availableOf: (id: string) => (storeId ? stock.data?.get(id) : undefined),
    eta: location?.service.serviceable ? location.service.eta_minutes : undefined,
  };
}

const gridCols = "grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 xl:grid-cols-6";

export function ProductGrid({ products, loading, className }: { products?: Product[]; loading?: boolean; className?: string }) {
  const { availableOf, eta } = useStockView();
  if (loading || !products) {
    return (
      <div className={cn(gridCols, className)}>
        {Array.from({ length: 12 }, (_, i) => (
          <ProductCardSkeleton key={i} />
        ))}
      </div>
    );
  }
  return (
    <div className={cn(gridCols, className)}>
      {products.map((p) => (
        <ProductCard key={p.id} product={p} available={availableOf(p.id)} eta={eta} />
      ))}
    </div>
  );
}

export function ProductRail({ products }: { products: Product[] }) {
  const { availableOf, eta } = useStockView();
  return (
    <div className="no-scrollbar -mx-4 flex snap-x gap-3 overflow-x-auto px-4 pb-1">
      {products.map((p) => (
        <ProductCard key={p.id} product={p} available={availableOf(p.id)} eta={eta} className="w-40 shrink-0 snap-start sm:w-44" />
      ))}
    </div>
  );
}
