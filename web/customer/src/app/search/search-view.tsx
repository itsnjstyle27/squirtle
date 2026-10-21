"use client";

import { useSearchParams } from "next/navigation";
import { ProductGrid } from "@/components/product-grid";
import { useSearch } from "@/lib/queries";

export function SearchView() {
  const q = useSearchParams().get("q") ?? "";
  const results = useSearch(q);

  if (!q.trim()) {
    return (
      <div className="flex flex-col items-center gap-2 py-20 text-center text-muted-foreground">
        <span className="text-5xl" aria-hidden="true">
          🔎
        </span>
        <p>Search for milk, bananas, coffee and more.</p>
      </div>
    );
  }

  return (
    <section aria-live="polite">
      <h1 className="mb-4 text-xl font-extrabold">
        {results.data ? `${results.data.length} result${results.data.length === 1 ? "" : "s"}` : "Searching"} for &ldquo;{q}&rdquo;
      </h1>
      {results.data && results.data.length === 0 ? (
        <div className="flex flex-col items-center gap-2 py-16 text-center">
          <span className="text-5xl" aria-hidden="true">
            🥲
          </span>
          <p className="font-semibold">No matches</p>
          <p className="text-sm text-muted-foreground">Try a different word, or check the spelling.</p>
        </div>
      ) : (
        <ProductGrid products={results.data} loading={results.isLoading} />
      )}
    </section>
  );
}
