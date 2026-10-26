"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Banknote, Check, CircleHelp, CreditCard, ExternalLink, Loader2, MessageSquareWarning, Phone, RotateCcw, Star, X } from "lucide-react";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { useEffect, useState } from "react";
import { toast } from "sonner";
import { BillCard, formatAddress } from "@/components/bill-card";
import { MapView, type MapMarker } from "@/components/map";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { api, ApiError } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useCart } from "@/lib/cart";
import { rupees, shortId } from "@/lib/format";
import { useOrderStream, type RiderPosition } from "@/lib/live";
import { useLocation } from "@/lib/location";
import { billOf, CANCELLABLE, headline, INSTRUCTION_LABELS, ISSUE_LABELS, journey, reasonText, statusTone, TERMINAL } from "@/lib/orders";
import { useIsClient } from "@/lib/persisted";
import type { Order } from "@/lib/types";
import { cn } from "@/lib/utils";

const JAEGER = process.env.NEXT_PUBLIC_JAEGER_URL ?? "http://localhost:16686";

export function OrderView({ id }: { id: string }) {
  const isClient = useIsClient();
  const { user, openLogin } = useAuth();
  const qc = useQueryClient();
  const router = useRouter();
  const payNow = useSearchParams().get("pay") === "1";
  const order = useQuery({
    queryKey: ["order", id],
    queryFn: () => api<Order>(`/v1/orders/${id}`),
    enabled: !!user,
    // SSE pushes changes; polling is the safety net if the stream drops.
    refetchInterval: (q) => (q.state.data && TERMINAL.includes(q.state.data.status) ? false : 4000),
  });
  const rider = useOrderStream(id, !!user);

  // Straight from checkout: open the payment page as soon as the intent exists.
  const intent = order.data?.status === "PAYMENT_PENDING" ? order.data.payment_intent_id : null;
  useEffect(() => {
    if (payNow && intent) router.replace(`/pay/${intent}`);
  }, [payNow, intent, router]);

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
  const arrived = o.status === "OUT_FOR_DELIVERY" && (rider?.progress ?? 0) >= 1;
  const h = arrived ? { title: "Your delivery partner has arrived", sub: "Share your delivery code to receive the order" } : headline(o.status);
  const tone = statusTone(o.status);
  const cod = o.payment_method === "cod";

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
          {cod && !TERMINAL.includes(o.status) && (
            <p className="mt-3 ml-2 inline-flex items-center gap-1.5 rounded-full bg-white/20 px-3 py-1 text-sm font-semibold backdrop-blur">
              <Banknote className="size-4" /> Pay {rupees(o.amount_to_collect_paise)} in cash at delivery
            </p>
          )}
          {o.status === "PAYMENT_PENDING" && o.payment_intent_id && <PayNow order={o} />}
          {(o.status === "CREATED" || o.status === "STOCK_RESERVED") && <Loader2 className="absolute top-5 right-5 size-6 animate-spin opacity-80" aria-hidden="true" />}
        </section>

        <section className="h-72 overflow-hidden rounded-2xl border sm:h-80">
          <OrderMap order={o} rider={rider} />
        </section>

        {o.status === "DELIVERED" && <AfterDelivery order={o} />}

        <section className="rounded-2xl border bg-card p-4">
          <h2 className="mb-3 font-extrabold">Order progress</h2>
          <Timeline order={o} arrived={arrived} />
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
          <section className={cn("rounded-2xl border border-primary/30 bg-accent p-4 text-center", arrived && "ring-4 ring-primary/30")} aria-label="Delivery code">
            <span className="block text-xs font-bold tracking-wide text-muted-foreground uppercase">Delivery code</span>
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
              const issue = o.issues?.find((i) => i.product_id === l.product_id);
              return (
                <li key={l.product_id} className="flex items-center gap-2 py-2">
                  <span className="text-xl" aria-hidden="true">
                    {l.emoji}
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate font-medium">{l.name}</span>
                    <span className="text-xs text-muted-foreground">
                      {l.unit} × {l.qty}
                      {missing > 0 && <span className="ml-1 font-semibold text-fizz">({missing} unavailable{cod ? ", not charged" : ", refunded"})</span>}
                      {issue && <span className="ml-1 font-semibold text-success">({ISSUE_LABELS[issue.kind] ?? issue.kind}: {rupees(issue.refund_paise)} refunded)</span>}
                    </span>
                  </span>
                  <span>{rupees(l.unit_price_paise * l.qty)}</span>
                </li>
              );
            })}
          </ul>
        </section>

        <BillCard bill={billOf(o)} />
        {o.refunded_paise > 0 && (
          <p className="-mt-2 rounded-xl bg-success-soft px-3 py-2 text-sm font-semibold text-success">{rupees(o.refunded_paise)} refunded to your original payment method</p>
        )}

        <section className="rounded-2xl border bg-card p-4 text-sm">
          <h2 className="mb-1 font-extrabold">Delivery details</h2>
          <p className="text-muted-foreground">
            <b className="text-foreground">{o.address.label}</b>: {formatAddress({ house: o.address.house ?? "", floor: o.address.floor ?? "", line: o.address.line, landmark: o.address.landmark ?? "" })}
          </p>
          {o.address.receiver_name && (
            <p className="mt-1 text-muted-foreground">
              Receiver: {o.address.receiver_name} {o.address.receiver_phone && `(${o.address.receiver_phone})`}
            </p>
          )}
          {(o.instructions.length > 0 || o.delivery_note) && (
            <ul className="mt-2 flex flex-wrap gap-1.5">
              {o.instructions.map((i) => (
                <li key={i} className="rounded-full bg-muted px-2 py-0.5 text-xs">
                  {INSTRUCTION_LABELS[i] ?? i}
                </li>
              ))}
              {o.delivery_note && <li className="rounded-full bg-muted px-2 py-0.5 text-xs">&ldquo;{o.delivery_note}&rdquo;</li>}
            </ul>
          )}
          <p className="mt-2 text-muted-foreground">Payment: {cod ? "Cash on delivery" : "Paid online"}</p>
        </section>

        {CANCELLABLE.includes(o.status) && (
          <Button
            variant="outline"
            onClick={() => {
              if (window.confirm(cod ? "Cancel this order?" : "Cancel this order? Any payment will be refunded.")) cancel.mutate();
            }}
            disabled={cancel.isPending}
          >
            {cancel.isPending ? <Loader2 className="animate-spin" /> : <X />}
            Cancel order
          </Button>
        )}
        <Button variant="ghost" asChild>
          <Link href="/help">
            <CircleHelp /> Need help with this order?
          </Link>
        </Button>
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

/** Reorder, rate and report: what Blinkit shows once an order is delivered. */
function AfterDelivery({ order }: { order: Order }) {
  const [issueOpen, setIssueOpen] = useState(false);
  return (
    <section className="flex flex-col gap-3 rounded-2xl border bg-card p-4">
      <div className="flex flex-wrap gap-2">
        <ReorderButton order={order} />
        {order.payment_method === "online" && (
          <Button variant="outline" onClick={() => setIssueOpen(true)}>
            <MessageSquareWarning /> Report an issue
          </Button>
        )}
      </div>
      <RateOrder order={order} />
      <ReportIssueDialog order={order} open={issueOpen} onOpenChange={setIssueOpen} />
    </section>
  );
}

export function ReorderButton({ order, size }: { order: Order; size?: "sm" }) {
  const { setQty } = useCart();
  const { storeId } = useLocation();
  const router = useRouter();
  return (
    <Button
      size={size}
      onClick={() => {
        if (storeId !== order.store.id) {
          toast.info(`This order came from our ${order.store.name} store. Set a location it serves to reorder.`);
          return;
        }
        for (const l of order.items ?? []) {
          setQty({ id: l.product_id, name: l.name, unit: l.unit, emoji: l.emoji, price_paise: l.unit_price_paise, mrp_paise: l.unit_price_paise }, l.qty);
        }
        toast.success("Items added to your cart");
        router.push("/checkout");
      }}
    >
      <RotateCcw /> Order again
    </Button>
  );
}

function RateOrder({ order }: { order: Order }) {
  const qc = useQueryClient();
  const [stars, setStars] = useState(0);
  const [riderStars, setRiderStars] = useState(0);
  const [comment, setComment] = useState("");
  const rate = useMutation({
    mutationFn: () => api<Order>(`/v1/orders/${order.id}/rating`, { method: "POST", json: { stars, rider_stars: riderStars || null, comment } }),
    onSuccess: (o) => {
      qc.setQueryData(["order", order.id], o);
      toast.success("Thanks for your feedback!");
    },
  });
  if (order.rating) {
    return (
      <p className="flex items-center gap-1 text-sm">
        You rated this order <Stars value={order.rating.stars} />
        {order.rating.comment && <span className="text-muted-foreground">: &ldquo;{order.rating.comment}&rdquo;</span>}
      </p>
    );
  }
  return (
    <div className="flex flex-col gap-2">
      <b className="text-sm">How was your order?</b>
      <StarPicker label="Rate your order" value={stars} onChange={setStars} />
      {order.rider && (
        <>
          <span className="text-xs text-muted-foreground">Rate {order.rider.name}, your delivery partner</span>
          <StarPicker label={`Rate ${order.rider.name}`} value={riderStars} onChange={setRiderStars} />
        </>
      )}
      {stars > 0 && (
        <>
          <Textarea value={comment} maxLength={280} onChange={(e) => setComment(e.target.value)} placeholder="Tell us more (optional)" aria-label="Comment" />
          <Button className="self-start" onClick={() => rate.mutate()} disabled={rate.isPending}>
            {rate.isPending && <Loader2 className="animate-spin" />} Submit rating
          </Button>
        </>
      )}
    </div>
  );
}

function StarPicker({ label, value, onChange }: { label: string; value: number; onChange: (v: number) => void }) {
  return (
    <div className="flex gap-1" role="radiogroup" aria-label={label}>
      {[1, 2, 3, 4, 5].map((n) => (
        <button key={n} type="button" role="radio" aria-checked={value === n} aria-label={`${n} star${n === 1 ? "" : "s"}`} onClick={() => onChange(n)}>
          <Star className={cn("size-7", n <= value ? "fill-amber-400 text-amber-400" : "text-muted-foreground")} />
        </button>
      ))}
    </div>
  );
}

function Stars({ value }: { value: number }) {
  return (
    <span className="inline-flex" aria-label={`${value} out of 5`}>
      {[1, 2, 3, 4, 5].map((n) => (
        <Star key={n} className={cn("size-4", n <= value ? "fill-amber-400 text-amber-400" : "text-muted-foreground")} />
      ))}
    </span>
  );
}

function ReportIssueDialog({ order, open, onOpenChange }: { order: Order; open: boolean; onOpenChange: (o: boolean) => void }) {
  const qc = useQueryClient();
  const reported = new Set((order.issues ?? []).map((i) => i.product_id));
  const lines = (order.items ?? []).filter((l) => !reported.has(l.product_id) && (l.picked_qty ?? l.qty) > 0);
  const [kind, setKind] = useState("missing");
  const [qty, setQtyMap] = useState<Record<string, number>>({});
  const [note, setNote] = useState("");
  const chosen = Object.entries(qty).filter(([, n]) => n > 0);
  const refund = chosen.reduce((sum, [pid, n]) => sum + n * (order.items?.find((l) => l.product_id === pid)?.unit_price_paise ?? 0), 0);

  const submit = useMutation({
    mutationFn: () =>
      api<Order>(`/v1/orders/${order.id}/issues`, {
        method: "POST",
        json: { kind, note, items: chosen.map(([product_id, n]) => ({ product_id, qty: n })) },
      }),
    meta: { silent: true },
    onSuccess: (o) => {
      qc.setQueryData(["order", order.id], o);
      toast.success(`Sorry about that. ${rupees(refund)} is being refunded to your original payment method.`);
      setQtyMap({});
      onOpenChange(false);
    },
    onError: (err) => toast.error(err instanceof ApiError ? err.message : "Couldn't report the issue"),
  });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Report an issue</DialogTitle>
          <DialogDescription>Pick what went wrong and the items affected. Refunds go back to your original payment method.</DialogDescription>
        </DialogHeader>
        <div className="flex flex-wrap gap-2" role="radiogroup" aria-label="What went wrong">
          {Object.entries(ISSUE_LABELS).map(([id, label]) => (
            <button
              key={id}
              type="button"
              role="radio"
              aria-checked={kind === id}
              onClick={() => setKind(id)}
              className={cn("rounded-full border px-3 py-1 text-sm", kind === id && "border-primary bg-accent font-semibold text-accent-foreground")}
            >
              {label}
            </button>
          ))}
        </div>
        <ul className="flex flex-col divide-y rounded-xl border">
          {lines.length === 0 && <li className="p-3 text-sm text-muted-foreground">Every item in this order has already been reported.</li>}
          {lines.map((l) => {
            const max = l.picked_qty ?? l.qty;
            const n = qty[l.product_id] ?? 0;
            return (
              <li key={l.product_id} className="flex items-center gap-3 p-3">
                <span className="text-2xl" aria-hidden="true">
                  {l.emoji}
                </span>
                <span className="min-w-0 flex-1 text-sm">
                  <b className="block truncate">{l.name}</b>
                  <span className="text-xs text-muted-foreground">
                    Received {max} × {rupees(l.unit_price_paise)}
                  </span>
                </span>
                <select
                  aria-label={`Units of ${l.name} affected`}
                  value={n}
                  onChange={(e) => setQtyMap({ ...qty, [l.product_id]: Number(e.target.value) })}
                  className="h-9 rounded-lg border bg-card px-2 text-sm"
                >
                  {Array.from({ length: max + 1 }, (_, i) => (
                    <option key={i} value={i}>
                      {i === 0 ? "None" : i}
                    </option>
                  ))}
                </select>
              </li>
            );
          })}
        </ul>
        <Textarea value={note} maxLength={280} onChange={(e) => setNote(e.target.value)} placeholder="Add details (optional)" aria-label="Details" />
        <DialogFooter>
          <Button onClick={() => submit.mutate()} disabled={chosen.length === 0 || submit.isPending}>
            {submit.isPending && <Loader2 className="animate-spin" />}
            Submit{refund > 0 ? ` and refund ${rupees(refund)}` : ""}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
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

function Timeline({ order, arrived }: { order: Order; arrived: boolean }) {
  const reached = new Map((order.history ?? []).map((h) => [h.to, h.at]));
  const failed = order.status === "CANCELLED" || order.status === "PAYMENT_FAILED";
  const all = journey(order);
  const steps = failed ? all.filter((s) => reached.has(s.status)) : all;
  return (
    <ol className="relative flex flex-col gap-0">
      {steps.map((s, i) => {
        const at = reached.get(s.status);
        const current = order.status === s.status;
        const label = s.status === "OUT_FOR_DELIVERY" && arrived ? "Arrived at your door" : s.label;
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
              <span className={cn("block text-sm font-semibold", !at && "text-muted-foreground")}>{label}</span>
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
