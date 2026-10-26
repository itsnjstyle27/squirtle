"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, CreditCard, ExternalLink, Loader2, Phone, X } from "lucide-react";
import Link from "next/link";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { MapView, type MapMarker } from "@/components/map";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { api } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { rupees, shortId } from "@/lib/format";
import { CANCELLABLE, headline, JOURNEY, reasonText, statusTone, TERMINAL } from "@/lib/orders";
import { useOrderStream, type RiderPosition } from "@/lib/live";
import { useIsClient } from "@/lib/persisted";
import type { Order } from "@/lib/types";
import { cn } from "@/lib/utils";

const JAEGER = process.env.NEXT_PUBLIC_JAEGER_URL ?? "http://localhost:16686";

export function OrderView({ id }: { id: string }) {
  const isClient = useIsClient();
  const { user, openLogin } = useAuth();
  const qc = useQueryClient();
  const order = useQuery({
    queryKey: ["order", id],
    queryFn: () => api<Order>(`/v1/orders/${id}`),
    enabled: !!user,
    // SSE pushes changes; polling is the safety net if the stream drops.
    refetchInterval: (q) => (q.state.data && TERMINAL.includes(q.state.data.status) ? false : 4000),
  });
  const rider = useOrderStream(id, !!user);

  const cancel = useMutation({
    mutationFn: () => api<Order>(`/v1/orders/${id}/cancel`, { method: "POST" }),
    onSuccess: (o) => {
      qc.setQueryData(["order", id], o);
      toast.success("Order cancelled");
    },
  });

  if (!isClient) return <Skeleton className="mx-auto h-96 max-w-5xl rounded-3xl" />;
  if (!user) {
    return (
      <div className="flex flex-col items-center gap-3 py-20 text-center">
        <p>Sign in to see this order.</p>
        <Button onClick={() => openLogin()}>Sign in</Button>
      </div>
    );
  }
  if (order.isLoading) return <Skeleton className="mx-auto h-96 max-w-5xl rounded-3xl" />;
  if (order.isError || !order.data) {
    return <p className="py-20 text-center text-muted-foreground">We couldn&apos;t find that order.</p>;
  }

  const o = order.data;
  const h = headline(o.status);
  const tone = statusTone(o.status);

  return (
    <div className="mx-auto grid max-w-6xl gap-6 lg:grid-cols-[1fr_22rem]">
      <div className="flex flex-col gap-4">
        <section
          className={cn(
            "relative overflow-hidden rounded-3xl p-5 text-white shadow-sm",
            tone === "good" && "bg-[linear-gradient(135deg,#0f9d74,#33c18f)]",
            tone === "bad" && "bg-[linear-gradient(135deg,#a33a3a,#d9604a)]",
            tone === "busy" && "bg-[linear-gradient(135deg,#5a3cf0,#9a3fd6)]",
          )}
          aria-live="polite"
        >
          <p className="text-xs font-semibold tracking-wide uppercase opacity-80">Order #{shortId(o.id)}</p>
          <h1 className="mt-1 text-2xl font-extrabold">{h.title}</h1>
          <p className="mt-0.5 text-sm opacity-90">{reasonText(o.cancel_reason) ?? h.sub}</p>
          {!TERMINAL.includes(o.status) && <DeliveryTimer placedAt={o.created_at} etaMinutes={o.eta_minutes} />}
          {o.status === "PAYMENT_PENDING" && o.payment_intent_id && <PayNow order={o} />}
          {(o.status === "CREATED" || o.status === "STOCK_RESERVED") && (
            <Loader2 className="absolute top-5 right-5 size-6 animate-spin opacity-80" aria-hidden="true" />
          )}
        </section>

        <section className="h-72 overflow-hidden rounded-2xl border sm:h-80">
          <OrderMap order={o} rider={rider} />
        </section>

        <section className="rounded-2xl border bg-card p-4">
          <h2 className="mb-3 font-extrabold">Order progress</h2>
          <Timeline order={o} />
        </section>
      </div>

      <aside className="flex flex-col gap-4">
        {o.rider && (
          <section className="flex items-center gap-3 rounded-2xl border bg-card p-4">
            <span className="flex size-11 items-center justify-center rounded-full bg-accent text-2xl" aria-hidden="true">
              🛵
            </span>
            <span className="min-w-0 flex-1">
              <b className="block">{o.rider.name}</b>
              <span className="text-xs text-muted-foreground">Your delivery partner</span>
            </span>
            <Button variant="outline" size="icon" asChild>
              <a href={`tel:${o.rider.phone}`} aria-label={`Call ${o.rider.name}`}>
                <Phone />
              </a>
            </Button>
          </section>
        )}

        {o.delivery_code && (o.status === "RIDER_ASSIGNED" || o.status === "OUT_FOR_DELIVERY") && (
          <section className="rounded-2xl border border-primary/30 bg-accent p-4 text-center" aria-label="Delivery code">
            <span className="block text-xs font-bold uppercase tracking-wide text-muted-foreground">Delivery code</span>
            <b className="my-1 block font-mono text-4xl tracking-[0.3em]">{o.delivery_code}</b>
            <span className="text-xs text-muted-foreground">Tell this to your rider when they arrive. Do not share it before.</span>
          </section>
        )}

        <section className="rounded-2xl border bg-card p-4 text-sm">
          <h2 className="mb-2 font-extrabold">
            {o.items?.length ?? 0} item{o.items?.length === 1 ? "" : "s"} from {o.store.name}
          </h2>
          <ul className="flex flex-col divide-y">
            {o.items?.map((l) => {
              const missing = l.picked_qty !== null && l.picked_qty < l.qty ? l.qty - l.picked_qty : 0;
              return (
                <li key={l.product_id} className="flex items-center gap-2 py-2">
                  <span className="text-xl" aria-hidden="true">
                    {l.emoji}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-medium">{l.name}</span>
                    <span className="text-xs text-muted-foreground">
                      {l.unit} × {l.qty}
                      {missing > 0 && <span className="ml-1 font-semibold text-fizz">({missing} unavailable, refunded)</span>}
                    </span>
                  </span>
                  <span>{rupees(l.unit_price_paise * l.qty)}</span>
                </li>
              );
            })}
          </ul>
          <Separator className="my-2" />
          <Row label="Items" value={rupees(o.subtotal_paise)} />
          <Row label="Delivery" value={o.delivery_fee_paise ? rupees(o.delivery_fee_paise) : "FREE"} />
          <Row label="Total" value={rupees(o.total_paise)} className="font-bold" />
          {o.refunded_paise > 0 && <Row label="Refunded" value={`-${rupees(o.refunded_paise)}`} className="font-semibold text-success" />}
          <p className="mt-3 text-xs text-muted-foreground">
            Deliver to <b>{o.address.label}</b>: {o.address.line}
          </p>
        </section>

        {CANCELLABLE.includes(o.status) && (
          <Button
            variant="outline"
            onClick={() => {
              if (window.confirm("Cancel this order? Any payment will be refunded.")) cancel.mutate();
            }}
            disabled={cancel.isPending}
          >
            {cancel.isPending ? <Loader2 className="animate-spin" /> : <X />}
            Cancel order
          </Button>
        )}
        {o.trace_id && (
          <a
            href={`${JAEGER}/trace/${o.trace_id}`}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center justify-center gap-1 text-xs text-muted-foreground hover:text-foreground"
          >
            View this order&apos;s trace in Jaeger <ExternalLink className="size-3" />
          </a>
        )}
        <Link href="/orders" className="text-center text-sm font-semibold text-primary hover:underline">
          All orders
        </Link>
      </aside>
    </div>
  );
}

function PayNow({ order }: { order: Order }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const left = order.payment_due_at ? Math.max(0, new Date(order.payment_due_at).getTime() - now) : 0;
  const mm = Math.floor(left / 60000);
  const ss = Math.floor((left % 60000) / 1000)
    .toString()
    .padStart(2, "0");
  return (
    <div className="mt-4 flex flex-wrap items-center gap-3">
      <Button asChild size="lg" className="h-11 rounded-xl bg-white font-bold text-primary hover:bg-white/90">
        <Link href={`/pay/${order.payment_intent_id}`}>
          <CreditCard /> Pay {rupees(order.total_paise)}
        </Link>
      </Button>
      {order.payment_due_at && (
        <span className="text-sm opacity-90">
          Items held for <b className="tabular-nums">{mm}:{ss}</b>
        </span>
      )}
    </div>
  );
}

/** Counts down from the moment the order was placed to the promised delivery time. */
function DeliveryTimer({ placedAt, etaMinutes }: { placedAt: string; etaMinutes: number }) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const left = Math.round((new Date(placedAt).getTime() + etaMinutes * 60_000 - now) / 1000);
  const mm = String(Math.floor(Math.abs(left) / 60)).padStart(2, "0");
  const ss = String(Math.abs(left) % 60).padStart(2, "0");
  return (
    <p className="mt-3 inline-flex items-center gap-2 rounded-full bg-white/20 px-3 py-1 text-sm font-semibold backdrop-blur" role="timer" aria-label="Time left for delivery">
      <span className="font-mono text-base tabular-nums">{left >= 0 ? `${mm}:${ss}` : `+${mm}:${ss}`}</span>
      <span>{left >= 0 ? "until your delivery" : "over the estimate, almost there"}</span>
    </p>
  );
}

function OrderMap({ order, rider }: { order: Order; rider: RiderPosition | null }) {
  const markers: MapMarker[] = [
    { id: "store", lat: order.store.lat, lng: order.store.lng, kind: "emoji", emoji: "🏬", label: `${order.store.name} store` },
    { id: "home", lat: order.address.lat, lng: order.address.lng, kind: "emoji", emoji: "🏠", label: order.address.label },
  ];
  const showRider = rider && (order.status === "OUT_FOR_DELIVERY" || order.status === "RIDER_ASSIGNED");
  if (showRider) {
    markers.push({ id: "rider", lat: rider.lat, lng: rider.lng, kind: "emoji", emoji: "🛵", label: "Your rider", moving: true });
  }
  return (
    <MapView
      center={[order.address.lat, order.address.lng]}
      fitTo={[
        [order.store.lat, order.store.lng],
        [order.address.lat, order.address.lng],
      ]}
      markers={markers}
      line={[
        [order.store.lat, order.store.lng],
        [order.address.lat, order.address.lng],
      ]}
    />
  );
}

function Timeline({ order }: { order: Order }) {
  const reached = new Map((order.history ?? []).map((h) => [h.to, h.at]));
  const failed = order.status === "CANCELLED" || order.status === "PAYMENT_FAILED";
  const steps = failed ? JOURNEY.filter((s) => reached.has(s.status)) : JOURNEY;
  return (
    <ol className="relative flex flex-col gap-0">
      {steps.map((s, i) => {
        const at = reached.get(s.status);
        const current = order.status === s.status;
        return (
          <li key={s.status} className="relative flex gap-3 pb-4 last:pb-0">
            {i < steps.length - 1 + (failed ? 1 : 0) && (
              <span className={cn("absolute top-7 left-[13px] h-[calc(100%-1.5rem)] w-0.5", at ? "bg-primary" : "bg-border")} aria-hidden="true" />
            )}
            <span
              className={cn(
                "relative z-10 flex size-7 shrink-0 items-center justify-center rounded-full border-2 text-sm",
                at ? "border-primary bg-primary text-primary-foreground" : "border-border bg-card text-muted-foreground",
                current && !TERMINAL.includes(order.status) && "ring-4 ring-primary/20",
              )}
            >
              {at ? <Check className="size-4" /> : <span aria-hidden="true">{s.emoji}</span>}
            </span>
            <span className="pt-0.5">
              <span className={cn("block text-sm font-semibold", !at && "text-muted-foreground")}>{s.label}</span>
              {at && <span className="text-xs text-muted-foreground">{new Date(at).toLocaleTimeString([], { hour: "numeric", minute: "2-digit", second: "2-digit" })}</span>}
            </span>
          </li>
        );
      })}
      {failed && (
        <li className="relative flex gap-3">
          <span className="relative z-10 flex size-7 shrink-0 items-center justify-center rounded-full bg-destructive text-white">
            <X className="size-4" />
          </span>
          <span className="pt-0.5">
            <span className="block text-sm font-semibold">{order.status === "CANCELLED" ? "Cancelled" : "Payment failed"}</span>
            <span className="text-xs text-muted-foreground">{reasonText(order.cancel_reason)}</span>
          </span>
        </li>
      )}
    </ol>
  );
}

function Row({ label, value, className }: { label: string; value: string; className?: string }) {
  return (
    <div className={cn("flex justify-between py-0.5", className)}>
      <span className="text-muted-foreground">{label}</span>
      <span>{value}</span>
    </div>
  );
}
