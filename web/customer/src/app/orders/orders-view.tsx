"use client";

import { ChevronRight, Star } from "lucide-react";
import Link from "next/link";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useAuth } from "@/lib/auth";
import { rupees, shortId } from "@/lib/format";
import { headline, statusTone } from "@/lib/orders";
import { useIsClient } from "@/lib/persisted";
import { useMyOrders } from "@/lib/queries";
import { cn } from "@/lib/utils";
import { ReorderButton } from "./[id]/order-view";

export function OrdersView() {
  const isClient = useIsClient();
  const { user, openLogin } = useAuth();
  const orders = useMyOrders();

  if (!isClient) return <Skeleton className="mx-auto h-64 max-w-2xl" />;
  if (!user) {
    return (
      <div className="flex flex-col items-center gap-3 py-20 text-center">
        <p>Sign in to see your orders.</p>
        <Button onClick={() => openLogin()}>Sign in</Button>
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-2xl">
      <h1 className="mb-4 text-2xl font-extrabold">My orders</h1>
      {orders.isLoading ? (
        <div className="flex flex-col gap-3">
          {Array.from({ length: 4 }, (_, i) => (
            <Skeleton key={i} className="h-24 rounded-2xl" />
          ))}
        </div>
      ) : !orders.data?.length ? (
        <div className="flex flex-col items-center gap-3 rounded-3xl border bg-card py-14 text-center">
          <span className="text-5xl" aria-hidden="true">
            🛍️
          </span>
          <p className="font-semibold">No orders yet</p>
          <Button asChild>
            <Link href="/">Start shopping</Link>
          </Button>
        </div>
      ) : (
        <ul className="flex flex-col gap-3">
          {orders.data.map((o) => {
            const tone = statusTone(o.status);
            return (
              <li key={o.id} className="overflow-hidden rounded-2xl border bg-card transition-shadow hover:shadow-md">
                <Link href={`/orders/${o.id}`} className="flex items-center gap-3 p-4">
                  <span className="flex -space-x-2 text-2xl" aria-hidden="true">
                    {(o.items ?? []).slice(0, 3).map((l) => (
                      <span key={l.product_id} className="flex size-10 items-center justify-center rounded-full border-2 border-card bg-muted">
                        {l.emoji}
                      </span>
                    ))}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="flex flex-wrap items-center gap-2">
                      <b>#{shortId(o.id)}</b>
                      <span
                        className={cn(
                          "rounded-full px-2 py-0.5 text-xs font-semibold",
                          tone === "good" && "bg-success-soft text-success",
                          tone === "bad" && "bg-destructive/10 text-destructive",
                          tone === "busy" && "bg-accent text-accent-foreground",
                        )}
                      >
                        {headline(o.status).title}
                      </span>
                      {o.payment_method === "cod" && <span className="rounded-full bg-muted px-2 py-0.5 text-xs font-semibold">Cash</span>}
                    </span>
                    <span className="block text-xs text-muted-foreground">
                      {new Date(o.created_at).toLocaleString([], { dateStyle: "medium", timeStyle: "short" })} · {o.store.name}
                    </span>
                  </span>
                  <span className="text-right">
                    <b className="block">{rupees(o.total_paise)}</b>
                    {o.refunded_paise > 0 && <span className="text-xs text-success">-{rupees(o.refunded_paise)} refunded</span>}
                  </span>
                  <ChevronRight className="size-4 text-muted-foreground" />
                </Link>
                {o.status === "DELIVERED" && (
                  <div className="flex items-center justify-between gap-2 border-t bg-muted/30 px-4 py-2">
                    {o.rating ? (
                      <span className="flex items-center gap-1 text-xs text-muted-foreground">
                        <Star className="size-3.5 fill-amber-400 text-amber-400" /> You rated {o.rating.stars}/5
                      </span>
                    ) : (
                      <Link href={`/orders/${o.id}`} className="text-xs font-semibold text-primary hover:underline">
                        Rate this order
                      </Link>
                    )}
                    <ReorderButton order={o} size="sm" />
                  </div>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
