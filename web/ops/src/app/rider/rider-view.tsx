"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Banknote, Bike, CheckCircle2, Loader2, MapPin, Navigation, Package, Phone, StickyNote } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { MapView, type MapMarker } from "@/components/map";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { api } from "@/lib/api";
import { doorAddress, INSTRUCTION_LABELS, rupees, shortId } from "@/lib/format";
import { useLive } from "@/lib/live";
import { ALL_STORES, useSession, useStoresQueryFn } from "@/lib/session";
import type { Delivery, PickTask, Rider } from "@/lib/types";
import { cn } from "@/lib/utils";

type Ping = { lat: number; lng: number; progress: number; eta: number };

/**
 * The delivery partner's app, simulated: pick a rider and run their trip.
 * Assigned → picked up at the store → riding (GPS simulated) → arrived →
 * customer's code (and cash, for cash orders) → delivered.
 */
export function RiderApp() {
  const { storeId } = useSession();
  const qc = useQueryClient();
  const [riderId, setRiderId] = useState<string | null>(null);
  const [ping, setPing] = useState<Ping | null>(null);
  const stores = useQuery({ queryKey: ["stores"], queryFn: useStoresQueryFn(), staleTime: Infinity });
  const store = stores.data?.find((s) => s.id === storeId);
  const riders = useQuery({
    queryKey: ["riders", storeId],
    queryFn: () => api<{ riders: Rider[] }>(`/v1/ops/riders?store_id=${storeId}`).then((r) => r.riders),
    enabled: storeId !== ALL_STORES,
    refetchInterval: 5000,
  });
  const rider = riders.data?.find((r) => r.id === riderId) ?? null;
  const orderId = rider?.current_order_id ?? null;
  const trip = useQuery({
    queryKey: ["pick", orderId],
    queryFn: () => api<PickTask>(`/v1/ops/picks/${orderId}`),
    enabled: !!orderId,
    refetchInterval: 5000,
  });
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ["riders", storeId] });
    qc.invalidateQueries({ queryKey: ["pick", orderId] });
    qc.invalidateQueries({ queryKey: ["deliveries", storeId] });
  };
  useLive((e) => {
    if (e.type === "RiderLocationUpdated") {
      if (String(e.data.rider_id) === riderId) {
        setPing({ lat: Number(e.data.lat), lng: Number(e.data.lng), progress: Number(e.data.progress), eta: Number(e.data.eta_seconds) });
      }
      return;
    }
    refresh();
  });

  if (storeId === ALL_STORES) {
    return <p className="rounded-xl border border-dashed p-6 text-center text-sm text-muted-foreground">Choose a store in the top bar, then pick a rider.</p>;
  }
  if (riders.isLoading || !store) return <Skeleton className="h-96 rounded-3xl" />;

  return (
    <div className="grid gap-6 lg:grid-cols-[18rem_1fr]">
      <section aria-label="Riders" className="flex flex-col gap-2">
        <h1 className="text-2xl font-extrabold">Rider app</h1>
        <p className="text-sm text-muted-foreground">Sign in as one of {store.name}&apos;s delivery partners.</p>
        {(riders.data ?? []).map((r) => (
          <button
            key={r.id}
            type="button"
            onClick={() => {
              setRiderId(r.id);
              setPing(null);
            }}
            className={cn("flex items-center gap-3 rounded-xl border bg-card p-3 text-left hover:bg-muted", riderId === r.id && "border-primary bg-accent/60")}
          >
            <span className="flex size-10 items-center justify-center rounded-full bg-accent text-xl" aria-hidden="true">
              🛵
            </span>
            <span className="min-w-0 flex-1">
              <b className="block text-sm">{r.name}</b>
              <span className="text-xs text-muted-foreground">{r.status === "AVAILABLE" ? "Free" : r.status === "ASSIGNED" ? "Order to pick up" : "On a delivery"}</span>
            </span>
            {r.current_order_id && <span className="rounded bg-muted px-1.5 py-0.5 font-mono text-xs">#{shortId(r.current_order_id)}</span>}
          </button>
        ))}
      </section>

      <section aria-label="Trip" className="flex min-w-0 flex-col gap-4">
        {!rider ? (
          <Placeholder text="Pick a rider on the left to open their app." />
        ) : !orderId ? (
          <Placeholder text={`${rider.name} is free. New orders are assigned automatically once the store packs them.`} />
        ) : !trip.data ? (
          <Skeleton className="h-80 rounded-2xl" />
        ) : (
          <Trip rider={rider} task={trip.data} ping={ping} store={store} onChange={refresh} />
        )}
      </section>
    </div>
  );
}

function Trip({
  rider,
  task,
  ping,
  store,
  onChange,
}: {
  rider: Rider;
  task: PickTask;
  ping: Ping | null;
  store: { name: string; lat: number; lng: number };
  onChange: () => void;
}) {
  const [code, setCode] = useState("");
  const [cash, setCash] = useState(false);
  const d: Delivery | null = task.delivery;
  const riding = d?.status === "OUT_FOR_DELIVERY";
  const arrived = riding && (ping?.progress ?? 0) >= 1;
  const due = task.cash_to_collect_paise;

  const start = useMutation({
    mutationFn: () => api(`/v1/ops/deliveries/${task.order_id}/start`, { method: "POST", json: {} }),
    onSuccess: () => {
      toast.success("Trip started. Ride safe!");
      onChange();
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Could not start the trip"),
  });
  const deliver = useMutation({
    mutationFn: () => api(`/v1/ops/deliveries/${task.order_id}/deliver`, { method: "POST", json: { code, cash_collected: cash } }),
    onSuccess: () => {
      toast.success("Delivered. Great job!");
      setCode("");
      setCash(false);
      onChange();
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Could not hand over"),
  });

  const markers: MapMarker[] = [
    { id: "store", lat: store.lat, lng: store.lng, kind: "emoji", emoji: "🏬", label: `${store.name} store` },
    { id: "home", lat: task.address_lat, lng: task.address_lng, kind: "emoji", emoji: "🏠", label: task.customer_name || "Customer" },
  ];
  const pos = ping ?? { lat: rider.lat, lng: rider.lng };
  markers.push({ id: "me", lat: pos.lat, lng: pos.lng, kind: "emoji", emoji: "🛵", label: rider.name, moving: true });

  return (
    <>
      <div className="h-72 overflow-hidden rounded-2xl border">
        <MapView
          center={[pos.lat, pos.lng]}
          markers={markers}
          fitTo={[
            [store.lat, store.lng],
            [task.address_lat, task.address_lng],
          ]}
          line={[
            [store.lat, store.lng],
            [task.address_lat, task.address_lng],
          ]}
        />
      </div>

      <div className={cn("rounded-2xl p-4 text-white", arrived ? "bg-[linear-gradient(135deg,#0f9d74,#33c18f)]" : "bg-[linear-gradient(135deg,#5a3cf0,#9a3fd6)]")}>
        <p className="text-xs font-semibold tracking-wide uppercase opacity-80">Order #{shortId(task.order_id)}</p>
        <h2 className="text-xl font-extrabold">{arrived ? "You have arrived" : riding ? "Heading to the customer" : "Pick up from the store"}</h2>
        <p className="text-sm opacity-90">
          {arrived
            ? "Ask the customer for their 4-digit delivery code."
            : riding
              ? ping
                ? `About ${Math.max(1, Math.round(ping.eta / 60))} min away (${Math.round(ping.progress * 100)}%)`
                : "GPS starting…"
              : `${store.name} store has the bag ready.`}
        </p>
        {riding && (
          <div className="mt-3 h-2 overflow-hidden rounded-full bg-white/25" role="progressbar" aria-valuenow={Math.round((ping?.progress ?? 0) * 100)}>
            <div className="h-full bg-white transition-all duration-700" style={{ width: `${(ping?.progress ?? 0) * 100}%` }} />
          </div>
        )}
      </div>

      <section className="flex flex-col gap-3 rounded-2xl border bg-card p-4 text-sm">
        <div className="flex items-start gap-3">
          <MapPin className="mt-0.5 size-5 shrink-0 text-primary" />
          <span className="min-w-0 flex-1">
            <b className="block">
              {task.customer_name || "Customer"} · {task.address_label}
            </b>
            <span className="text-muted-foreground">{doorAddress(task)}</span>
          </span>
          {task.receiver_phone && (
            <Button variant="outline" size="icon" asChild>
              <a href={`tel:${task.receiver_phone}`} aria-label="Call the customer">
                <Phone />
              </a>
            </Button>
          )}
        </div>
        <div className="flex items-start gap-3">
          <Package className="mt-0.5 size-5 shrink-0 text-primary" />
          <span>
            {task.items.reduce((n, i) => n + (i.picked_qty ?? i.qty), 0)} items {task.items.map((i) => i.emoji).join("")}
          </span>
        </div>
        {(task.instructions?.length > 0 || task.delivery_note) && (
          <div className="flex items-start gap-3">
            <StickyNote className="mt-0.5 size-5 shrink-0 text-primary" />
            <span className="flex flex-wrap gap-1.5">
              {task.instructions.map((i) => (
                <span key={i} className="rounded-full bg-muted px-2 py-0.5 text-xs font-semibold">
                  {INSTRUCTION_LABELS[i] ?? i}
                </span>
              ))}
              {task.delivery_note && <span className="rounded-full bg-muted px-2 py-0.5 text-xs">&ldquo;{task.delivery_note}&rdquo;</span>}
            </span>
          </div>
        )}
        <div className={cn("flex items-center gap-3 rounded-xl px-3 py-2 font-semibold", due > 0 ? "bg-fizz-soft text-fizz" : "bg-success-soft text-success")}>
          <Banknote className="size-5" />
          {due > 0 ? `Collect ${rupees(due)} in cash` : "Prepaid: nothing to collect"}
          {task.tip_paise > 0 && <span className="ml-auto text-xs">+{rupees(task.tip_paise)} tip for you</span>}
        </div>
      </section>

      {d?.status === "ASSIGNED" && (
        <Button size="lg" className="h-12 rounded-xl text-base font-bold" onClick={() => start.mutate()} disabled={start.isPending}>
          {start.isPending ? <Loader2 className="animate-spin" /> : <Bike />} Picked up, start trip
        </Button>
      )}
      {riding && (
        <form
          className="flex flex-col gap-3 rounded-2xl border bg-card p-4"
          onSubmit={(e) => {
            e.preventDefault();
            deliver.mutate();
          }}
        >
          <label className="flex flex-col gap-1.5 text-sm font-semibold">
            Customer&apos;s delivery code
            <Input
              value={code}
              onChange={(e) => setCode(e.target.value.replace(/\D/g, "").slice(0, 4))}
              inputMode="numeric"
              placeholder="4-digit code"
              className="font-mono text-lg tracking-[0.4em]"
              aria-label="Customer's delivery code"
            />
          </label>
          {due > 0 && (
            <label className="flex items-center gap-2 text-sm font-semibold">
              <input type="checkbox" checked={cash} onChange={(e) => setCash(e.target.checked)} className="size-4" />
              I collected {rupees(due)} in cash
            </label>
          )}
          <Button type="submit" size="lg" className="h-12 rounded-xl text-base font-bold" disabled={deliver.isPending || code.length !== 4 || (due > 0 && !cash)}>
            {deliver.isPending ? <Loader2 className="animate-spin" /> : <CheckCircle2 />} Hand over the order
          </Button>
          {!arrived && (
            <p className="flex items-center gap-1 text-xs text-muted-foreground">
              <Navigation className="size-3.5" /> Usually done at the door, once you have arrived.
            </p>
          )}
        </form>
      )}
    </>
  );
}

function Placeholder({ text }: { text: string }) {
  return <p className="rounded-2xl border border-dashed p-10 text-center text-sm text-muted-foreground">{text}</p>;
}
