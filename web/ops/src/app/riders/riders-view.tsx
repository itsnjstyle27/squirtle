"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Bike, CheckCircle2, Phone } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { MapView, type MapMarker } from "@/components/map";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import { rupees, shortId } from "@/lib/format";
import { useLive } from "@/lib/live";
import { ALL_STORES, useSession, useStoresQueryFn } from "@/lib/session";
import type { Delivery, PickTask, Rider } from "@/lib/types";

const statusStyle: Record<Rider["status"], string> = {
  AVAILABLE: "bg-success-soft text-success",
  ASSIGNED: "bg-accent text-accent-foreground",
  DELIVERING: "bg-fizz-soft text-fizz",
  OFFLINE: "bg-muted text-muted-foreground",
};

type Ping = { lat: number; lng: number; progress: number; eta: number };

export function RidersView() {
  const { storeId } = useSession();
  const qc = useQueryClient();
  const [pings, setPings] = useState<Record<string, Ping>>({});
  const stores = useQuery({ queryKey: ["stores"], queryFn: useStoresQueryFn(), staleTime: Infinity });
  const store = stores.data?.find((s) => s.id === storeId);
  const riders = useQuery({
    queryKey: ["riders", storeId],
    queryFn: () => api<{ riders: Rider[] }>(`/v1/ops/riders?store_id=${storeId}`).then((r) => r.riders),
    enabled: storeId !== ALL_STORES,
    refetchInterval: 5000,
  });
  const deliveries = useQuery({
    queryKey: ["deliveries", storeId],
    queryFn: () => api<{ deliveries: Delivery[] }>(`/v1/ops/deliveries?store_id=${storeId}`).then((r) => r.deliveries),
    enabled: storeId !== ALL_STORES,
    refetchInterval: 5000,
  });
  useLive((e) => {
    if (e.type === "RiderLocationUpdated") {
      const d = e.data;
      setPings((p) => ({ ...p, [String(d.rider_id)]: { lat: Number(d.lat), lng: Number(d.lng), progress: Number(d.progress), eta: Number(d.eta_seconds) } }));
      return;
    }
    qc.invalidateQueries({ queryKey: ["riders", storeId] });
    qc.invalidateQueries({ queryKey: ["deliveries", storeId] });
  });
  const act = useMutation({
    mutationFn: (path: string) => api(path, { method: "POST", json: {} }),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["riders", storeId] });
      qc.invalidateQueries({ queryKey: ["deliveries", storeId] });
    },
  });

  if (storeId === ALL_STORES) return <p className="rounded-xl border border-dashed p-6 text-center text-sm text-muted-foreground">Choose a store in the top bar to see its riders and deliveries.</p>;
  if (riders.isLoading || !store) return <Skeleton className="h-96 rounded-3xl" />;

  const markers: MapMarker[] = [
    { id: "store", lat: store.lat, lng: store.lng, kind: "emoji", emoji: "🏬", label: `${store.name} store` },
    ...(riders.data ?? [])
      .filter((r) => r.status === "DELIVERING")
      .map((r) => {
        const p = pings[r.id];
        return { id: r.id, lat: p?.lat ?? r.lat, lng: p?.lng ?? r.lng, kind: "emoji" as const, emoji: "🛵", label: r.name, moving: true };
      }),
    ...(deliveries.data ?? []).map((d) => ({ id: `to-${d.order_id}`, lat: d.to_lat, lng: d.to_lng, kind: "emoji" as const, emoji: "🏠", label: `#${shortId(d.order_id)}` })),
  ];

  return (
    <div className="flex flex-col gap-4">
      <h1 className="text-2xl font-extrabold">Riders · {store.name}</h1>
      <div className="grid gap-4 lg:grid-cols-[1fr_24rem]">
        <section className="h-80 overflow-hidden rounded-2xl border lg:h-[28rem]">
          <MapView
            center={[store.lat, store.lng]}
            zoom={14}
            markers={markers}
            circles={[{ id: "radius", lat: store.lat, lng: store.lng, radius: store.radius_m }]}
          />
        </section>
        <section className="flex flex-col gap-3" aria-label="Active deliveries">
          <h2 className="font-bold">Active deliveries</h2>
          {(deliveries.data ?? []).length === 0 && <p className="rounded-xl border border-dashed p-6 text-center text-sm text-muted-foreground">No orders on the road</p>}
          {(deliveries.data ?? []).map((d) => {
            const p = pings[d.rider_id];
            return (
              <div key={d.order_id} className="flex flex-col gap-2 rounded-xl border bg-card p-3">
                <div className="flex items-center justify-between">
                  <b>#{shortId(d.order_id)}</b>
                  <Badge variant="secondary">{d.status.replaceAll("_", " ").toLowerCase()}</Badge>
                </div>
                <span className="text-sm">🛵 {d.rider_name}</span>
                {d.status === "OUT_FOR_DELIVERY" && (
                  <div className="h-2 overflow-hidden rounded-full bg-muted" role="progressbar" aria-valuenow={Math.round((p?.progress ?? 0) * 100)}>
                    <div className="h-full bg-primary transition-all duration-700" style={{ width: `${(p?.progress ?? 0) * 100}%` }} />
                  </div>
                )}
                {d.status === "ASSIGNED" ? (
                  <Button onClick={() => act.mutate(`/v1/ops/deliveries/${d.order_id}/start`, { onSuccess: () => toast.success("Rider is on the way") })} disabled={act.isPending}>
                    <Bike /> Start delivery
                  </Button>
                ) : (
                  <HandOver orderId={d.order_id} arrived={!!p && p.progress >= 1} etaSeconds={p?.eta} onDone={() => {
                    qc.invalidateQueries({ queryKey: ["riders", storeId] });
                    qc.invalidateQueries({ queryKey: ["deliveries", storeId] });
                  }} />
                )}
              </div>
            );
          })}
        </section>
      </div>
      <div className="overflow-hidden rounded-2xl border bg-card">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Rider</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Order</TableHead>
              <TableHead>Phone</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {(riders.data ?? []).map((r) => (
              <TableRow key={r.id}>
                <TableCell className="font-semibold">{r.name}</TableCell>
                <TableCell>
                  <span className={`rounded-full px-2 py-0.5 text-xs font-semibold ${statusStyle[r.status]}`}>{r.status.toLowerCase()}</span>
                </TableCell>
                <TableCell>{r.current_order_id ? `#${shortId(r.current_order_id)}` : "—"}</TableCell>
                <TableCell className="text-muted-foreground">
                  <Phone className="mr-1 inline size-3" />
                  {r.phone}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  );
}

/** The rider's last step: the customer reads out their delivery code. */
function HandOver({ orderId, arrived, etaSeconds, onDone }: { orderId: string; arrived: boolean; etaSeconds?: number; onDone: () => void }) {
  const [code, setCode] = useState("");
  const [cash, setCash] = useState(false);
  const task = useQuery({ queryKey: ["pick", orderId], queryFn: () => api<PickTask>(`/v1/ops/picks/${orderId}`), staleTime: 30_000 });
  const due = task.data?.cash_to_collect_paise ?? 0;
  const deliver = useMutation({
    mutationFn: () => api(`/v1/ops/deliveries/${orderId}/deliver`, { method: "POST", json: { code, cash_collected: cash } }),
    onSuccess: () => {
      toast.success("Delivered");
      onDone();
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : "Could not hand over"),
  });
  return (
    <form
      className="flex flex-wrap gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        deliver.mutate();
      }}
    >
      {due > 0 && (
        <label className="flex w-full items-center gap-2 rounded-lg bg-fizz-soft px-2 py-1.5 text-sm font-semibold">
          <input type="checkbox" checked={cash} onChange={(e) => setCash(e.target.checked)} className="size-4" />
          Collected {rupees(due)} in cash
        </label>
      )}
      <Input
        value={code}
        onChange={(e) => setCode(e.target.value.replace(/\D/g, "").slice(0, 4))}
        inputMode="numeric"
        placeholder="Delivery code"
        aria-label="Delivery code from the customer"
        className="font-mono"
      />
      <Button type="submit" variant={arrived ? "default" : "outline"} disabled={deliver.isPending || code.length !== 4 || (due > 0 && !cash)}>
        <CheckCircle2 /> {arrived ? "Hand over" : `Hand over${etaSeconds !== undefined ? ` (${etaSeconds}s away)` : ""}`}
      </Button>
    </form>
  );
}
