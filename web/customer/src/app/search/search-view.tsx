"use client";

import { useRouter, useSearchParams } from "next/navigation";
import { useState } from "react";
import { SORTS } from "@/app/category/[id]/category-view";
import { ProductGrid } from "@/components/product-grid";
import { useSearch, useSuggest } from "@/lib/queries";
import type { ProductSort } from "@/lib/types";

export function SearchView() {
  const q = useSearchParams().get("q") ?? "";
  const router = useRouter();
  const [sort, setSort] = useState<ProductSort>("relevance");
  const results = useSearch(q, sort);
  const trending = useSuggest("").data?.trending ?? [];

  if (!q.trim()) {
    return (
      <div className="flex flex-col items-center gap-4 py-16 text-center">
        <span className="text-5xl" aria-hidden="true">
          🔎
        </span>
        <p className="text-muted-foreground">Search for milk, bananas, coffee and more. Local names work too: try &ldquo;doodh&rdquo; or &ldquo;pyaz&rdquo;.</p>
        <TrendingChips terms={trending} onPick={(t) => router.push(`/search?q=${encodeURIComponent(t)}`)} />
      </div>
    );
  }

  return (
    <section aria-live="polite">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl font-extrabold">
          {results.data ? `${results.data.length} result${results.data.length === 1 ? "" : "s"}` : "Searching"} for &ldquo;{q}&rdquo;
        </h1>
        <label className="flex items-center gap-2 text-sm">
          <span className="text-muted-foreground">Sort by</span>
          <select value={sort} onChange={(e) => setSort(e.target.value as ProductSort)} className="h-9 rounded-lg border bg-card px-2 text-sm font-medium">
            {SORTS.map((s) => (
              <option key={s.id} value={s.id}>
                {s.label}
              </option>
            ))}
          </select>
        </label>
      </div>
      {results.data && results.data.length === 0 ? (
        <div className="flex flex-col items-center gap-3 py-16 text-center">
          <span className="text-5xl" aria-hidden="true">
            🥲
          </span>
          <p className="font-semibold">No matches for &ldquo;{q}&rdquo;</p>
          <p className="text-sm text-muted-foreground">Check the spelling, or try one of these:</p>
          <TrendingChips terms={trending} onPick={(t) => router.push(`/search?q=${encodeURIComponent(t)}`)} />
        </div>
      ) : (
        <ProductGrid products={results.data} loading={results.isLoading} />
      )}
    </section>
  );
}

function TrendingChips({ terms, onPick }: { terms: string[]; onPick: (t: string) => void }) {
  return (
    <div className="flex max-w-xl flex-wrap justify-center gap-2">
      {terms.map((t) => (
        <button key={t} type="button" onClick={() => onPick(t)} className="rounded-full border bg-card px-3 py-1 text-sm hover:bg-muted">
          {t}
        </button>
      ))}
    </div>
  );
}
