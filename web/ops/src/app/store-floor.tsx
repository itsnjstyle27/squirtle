"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Check, Loader2, Minus, PackageCheck, Play, Plus, Search, X } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { toast } from "sonner";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useDebounced } from "@/hooks/use-debounced";
import { api } from "@/lib/api";
import { INSTRUCTION_LABELS, doorAddress, rupees, shortId } from "@/lib/format";
import { useLive } from "@/lib/live";
import { ALL_STORES, useSession } from "@/lib/session";
import type { PickTask, Product, StockLevel } from "@/lib/types";
import { cn } from "@/lib/utils";

export function StoreFloor() {
  const { storeId } = useSession();
  return (
    <Tabs defaultValue="orders" className="gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-extrabold">Store floor</h1>
        <TabsList>
          <TabsTrigger value="orders">Orders</TabsTrigger>
          <TabsTrigger value="inventory">Inventory</TabsTrigger>
        </TabsList>
      </div>
      <TabsContent value="orders">
        <OrderQueue storeId={storeId} />
      </TabsContent>
      <TabsContent value="inventory">
        {storeId === ALL_STORES ? <ChooseStore what="stock levels" /> : <Inventory storeId={storeId} />}
      </TabsContent>
    </Tabs>
  );
}

const columns: { status: PickTask["status"]; title: string; hint: string }[] = [
  { status: "QUEUED", title: "New", hint: "Paid, waiting for a picker" },
  { status: "PICKING", title: "Picking", hint: "Mark each item picked or missing" },
  { status: "PICKED", title: "Ready to pack", hint: "Seal the bag" },
  { status: "PACKED", title: "Packed", hint: "Waiting for / handed to a rider" },
];

/** Green while on track, amber past half the promise, red once it is late. */
function slaTone(elapsedMs: number, etaMinutes: number): string {
  const promise = Math.max(etaMinutes, 1) * 60_000;
  if (elapsedMs > promise) return "bg-destructive/10 font-bold text-destructive";
  if (elapsedMs > promise / 2) return "bg-fizz-soft font-semibold text-fizz";
  return "bg-success-soft text-success";
}

function age(iso: string, now: number) {
  const s = Math.max(0, Math.floor((now - new Date(iso).getTime()) / 1000));
  return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`;
}

function OrderQueue({ storeId }: { storeId: string }) {
  const qc = useQueryClient();
  const [openId, setOpenId] = useState<string | null>(null);
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, []);
  const picks = useQuery({
    queryKey: ["picks", storeId],
    queryFn: () => api<{ picks: PickTask[] }>(`/v1/ops/picks?store_id=${storeId === ALL_STORES ? "" : storeId}`).then((r) => r.picks),
    refetchInterval: 5000,
  });
  useLive((e) => {
    if (e.type !== "RiderLocationUpdated") qc.invalidateQueries({ queryKey: ["picks", storeId] });
  });
  const open = picks.data?.find((t) => t.order_id === openId) ?? null;

  if (picks.isLoading) return <Skeleton className="h-96 rounded-3xl" />;
  return (
    <>
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
        {columns.map((col) => {
          const tasks = (picks.data ?? []).filter((t) => t.status === col.status);
          return (
            <section key={col.status} className="flex min-h-64 flex-col gap-2 rounded-2xl border bg-muted/40 p-3" aria-label={col.title}>
              <header className="flex items-center justify-between px-1">
                <span>
                  <b>{col.title}</b> <span className="text-xs text-muted-foreground">· {col.hint}</span>
                </span>
                <Badge variant="secondary">{tasks.length}</Badge>
              </header>
              {tasks.length === 0 && <p className="px-1 py-6 text-center text-sm text-muted-foreground">Nothing here</p>}
              {tasks.map((t) => (
                <button
                  key={t.order_id}
                  type="button"
                  onClick={() => setOpenId(t.order_id)}
                  className="flex flex-col gap-1 rounded-xl border bg-card p-3 text-left shadow-xs transition-shadow hover:shadow-md"
                >
                  <span className="flex items-center justify-between">
                    <b>#{shortId(t.order_id)}</b>
                    <span
                      title="Time since the customer placed the order"
                      className={cn(
                        "rounded-full px-1.5 text-xs tabular-nums",
                        slaTone(now - new Date(t.placed_at ?? t.created_at).getTime(), t.eta_minutes),
                      )}
                    >
                      {age(t.placed_at ?? t.created_at, now)}
                    </span>
                  </span>
                  <span className="text-sm">{t.customer_name || "Customer"} · {t.items.reduce((n, i) => n + i.qty, 0)} items</span>
                  {storeId === ALL_STORES && <span className="text-xs text-muted-foreground">🏬 {t.store_name}</span>}
                  <span className="flex flex-wrap gap-1">
                    {t.payment_method === "cod" && (
                      <span className="rounded bg-fizz-soft px-1.5 py-0.5 text-[11px] font-bold text-fizz">Cash {rupees(t.cash_to_collect_paise)}</span>
                    )}
                    {t.instructions?.length > 0 && <span className="rounded bg-muted px-1.5 py-0.5 text-[11px] font-semibold">{t.instructions.length} instruction{t.instructions.length === 1 ? "" : "s"}</span>}
                  </span>
                  <span className="text-2xl tracking-widest" aria-hidden="true">
                    {t.items.slice(0, 6).map((i) => i.emoji).join("")}
                  </span>
                  {t.status === "PACKED" && (
                    <span className="text-xs font-semibold text-muted-foreground">
                      {t.delivery ? `🛵 ${t.delivery.rider_name} assigned` : "Waiting for a free rider…"}
                    </span>
                  )}
                </button>
              ))}
            </section>
          );
        })}
      </div>
      <PickSheet task={open} onClose={() => setOpenId(null)} storeId={storeId} />
    </>
  );
}

function PickSheet({ task, onClose, storeId }: { task: PickTask | null; onClose: () => void; storeId: string }) {
  const qc = useQueryClient();
  const refresh = () => qc.invalidateQueries({ queryKey: ["picks", storeId] });
  const act = useMutation({
    mutationFn: ({ path, body }: { path: string; body?: unknown }) => api<PickTask>(path, { method: "POST", json: body ?? {} }),
    onSuccess: refresh,
  });
  if (!task) return null;
  const base = `/v1/ops/picks/${task.order_id}`;
  const allMarked = task.items.every((i) => i.picked_qty !== null);
  const picking = task.status === "PICKING";

  return (
    <Sheet open={!!task} onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="w-full gap-0 sm:max-w-lg">
        <SheetHeader className="border-b">
          <SheetTitle>Order #{shortId(task.order_id)}</SheetTitle>
          <SheetDescription>
            {task.customer_name || "Customer"} · {task.address_label}: {doorAddress(task)}
          </SheetDescription>
          <div className="flex flex-wrap gap-1.5 pt-1">
            <span className={cn("rounded px-1.5 py-0.5 text-xs font-bold", task.payment_method === "cod" ? "bg-fizz-soft text-fizz" : "bg-success-soft text-success")}>
              {task.payment_method === "cod" ? `Cash on delivery: collect ${rupees(task.cash_to_collect_paise)}` : "Paid online"}
            </span>
            {task.tip_paise > 0 && <span className="rounded bg-muted px-1.5 py-0.5 text-xs font-semibold">Tip {rupees(task.tip_paise)}</span>}
            {task.instructions?.map((i) => (
              <span key={i} className="rounded bg-muted px-1.5 py-0.5 text-xs">
                {INSTRUCTION_LABELS[i] ?? i}
              </span>
            ))}
            {task.delivery_note && <span className="rounded bg-muted px-1.5 py-0.5 text-xs">&ldquo;{task.delivery_note}&rdquo;</span>}
          </div>
        </SheetHeader>
        <ul className="flex flex-1 flex-col divide-y overflow-y-auto">
          {task.items.map((it) => {
            const done = it.picked_qty !== null;
            const missing = done && it.picked_qty! < it.qty;
            return (
              <li key={it.product_id} className="flex items-center gap-3 p-4">
                <span className="flex size-12 items-center justify-center rounded-xl bg-muted text-2xl">{it.emoji}</span>
                <span className="min-w-0 flex-1">
                  <b className="block truncate">{it.name}</b>
                  <span className="text-sm text-muted-foreground">
                    {it.unit} · need <b className="text-foreground">{it.qty}</b>
                  </span>
                  {done && (
                    <span className={cn("block text-xs font-semibold", missing ? "text-fizz" : "text-success")}>
                      {missing ? `Found ${it.picked_qty} of ${it.qty}` : "Picked"}
                    </span>
                  )}
                </span>
                {picking && (
                  <span className="flex items-center gap-1">
                    <Button
                      size="icon-sm"
                      variant="outline"
                      aria-label={`One fewer ${it.name}`}
                      disabled={act.isPending || (it.picked_qty ?? it.qty) <= 0}
                      onClick={() => act.mutate({ path: `${base}/items/${it.product_id}`, body: { picked_qty: Math.max(0, (it.picked_qty ?? it.qty) - 1) } })}
                    >
                      <Minus />
                    </Button>
                    <Button
                      size="sm"
                      variant={done && !missing ? "default" : "outline"}
                      onClick={() => act.mutate({ path: `${base}/items/${it.product_id}`, body: { picked_qty: it.qty } })}
                      disabled={act.isPending}
                    >
                      <Check /> All
                    </Button>
                    <Button
                      size="sm"
                      variant={done && it.picked_qty === 0 ? "destructive" : "outline"}
                      onClick={() => act.mutate({ path: `${base}/items/${it.product_id}`, body: { picked_qty: 0 } })}
                      disabled={act.isPending}
                    >
                      <X /> Missing
                    </Button>
                  </span>
                )}
              </li>
            );
          })}
        </ul>
        <div className="flex flex-col gap-2 border-t p-4">
          {task.status === "QUEUED" && (
            <Button size="lg" onClick={() => act.mutate({ path: `${base}/start` })} disabled={act.isPending}>
              <Play /> Start picking
            </Button>
          )}
          {picking && (
            <Button
              size="lg"
              onClick={() =>
                act.mutate(
                  { path: `${base}/complete` },
                  { onSuccess: () => toast.success("Picking done. Missing items are refunded automatically.") },
                )
              }
              disabled={!allMarked || act.isPending}
            >
              {act.isPending ? <Loader2 className="animate-spin" /> : <Check />}
              {allMarked ? "Finish picking" : "Mark every item first"}
            </Button>
          )}
          {task.status === "PICKED" && (
            <Button size="lg" onClick={() => act.mutate({ path: `${base}/pack` }, { onSuccess: () => toast.success("Packed. Finding a rider…") })} disabled={act.isPending}>
              <PackageCheck /> Pack order
            </Button>
          )}
          {task.status === "PACKED" && (
            <p className="text-center text-sm text-muted-foreground">
              {task.delivery ? `${task.delivery.rider_name} will pick this up. Send them from the Riders page.` : "Waiting for a free rider…"}
            </p>
          )}
        </div>
      </SheetContent>
    </Sheet>
  );
}

function Inventory({ storeId }: { storeId: string }) {
  const qc = useQueryClient();
  const [q, setQ] = useState("");
  const term = useDebounced(q, 200).toLowerCase();
  const [adjusting, setAdjusting] = useState<{ product: Product; level: StockLevel } | null>(null);
  const products = useQuery({
    queryKey: ["products"],
    queryFn: () => api<{ products: Product[] }>("/v1/products").then((r) => r.products),
    staleTime: Infinity,
  });
  const levels = useQuery({
    queryKey: ["levels", storeId],
    queryFn: () => api<{ items: StockLevel[] }>(`/v1/ops/stores/${storeId}/inventory`).then((r) => r.items),
    refetchInterval: 10_000,
  });
  useLive((e) => {
    if (e.type.startsWith("Stock")) qc.invalidateQueries({ queryKey: ["levels", storeId] });
  });

  const rows = useMemo(() => {
    const byId = new Map((levels.data ?? []).map((l) => [l.product_id, l]));
    return (products.data ?? [])
      .filter((p) => !term || p.name.toLowerCase().includes(term))
      .map((p) => ({ product: p, level: byId.get(p.id) ?? { product_id: p.id, on_hand: 0, reserved: 0, available: 0, updated_at: "" } }))
      .sort((a, b) => a.level.available - b.level.available);
  }, [products.data, levels.data, term]);

  if (products.isLoading || levels.isLoading) return <Skeleton className="h-96 rounded-3xl" />;
  return (
    <div className="flex flex-col gap-3">
      <div className="relative max-w-sm">
        <Search className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
        <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Find a product" className="pl-9" aria-label="Filter products" />
      </div>
      <div className="overflow-hidden rounded-2xl border bg-card">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Product</TableHead>
              <TableHead className="text-right">On hand</TableHead>
              <TableHead className="text-right">Reserved</TableHead>
              <TableHead className="text-right">Available</TableHead>
              <TableHead className="w-28" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map(({ product, level }) => (
              <TableRow key={product.id}>
                <TableCell>
                  <span className="mr-2" aria-hidden="true">
                    {product.emoji}
                  </span>
                  {product.name} <span className="text-xs text-muted-foreground">{product.unit}</span>
                </TableCell>
                <TableCell className="text-right tabular-nums">{level.on_hand}</TableCell>
                <TableCell className="text-right tabular-nums">{level.reserved > 0 ? <Badge variant="secondary">{level.reserved}</Badge> : 0}</TableCell>
                <TableCell className={cn("text-right font-bold tabular-nums", level.available === 0 ? "text-destructive" : level.available <= 5 ? "text-fizz" : "")}>
                  {level.available}
                </TableCell>
                <TableCell className="text-right">
                  <Button size="sm" variant="outline" onClick={() => setAdjusting({ product, level })}>
                    Adjust
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <AdjustDialog storeId={storeId} target={adjusting} onClose={() => setAdjusting(null)} />
    </div>
  );
}

function AdjustDialog({ storeId, target, onClose }: { storeId: string; target: { product: Product; level: StockLevel } | null; onClose: () => void }) {
  const qc = useQueryClient();
  const [delta, setDelta] = useState(10);
  const [reason, setReason] = useState("delivery received");
  const adjust = useMutation({
    mutationFn: () =>
      api<StockLevel>(`/v1/ops/stores/${storeId}/inventory/${target!.product.id}/adjust`, { method: "POST", json: { delta, reason } }),
    onSuccess: () => {
      toast.success("Stock updated");
      qc.invalidateQueries({ queryKey: ["levels", storeId] });
      onClose();
    },
  });
  if (!target) return null;
  return (
    <Dialog open={!!target} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-sm">
        <DialogHeader>
          <DialogTitle>
            {target.product.emoji} {target.product.name}
          </DialogTitle>
        </DialogHeader>
        <p className="text-sm text-muted-foreground">
          On hand {target.level.on_hand}, reserved {target.level.reserved}. On hand can&apos;t drop below what&apos;s reserved for open orders.
        </p>
        <div className="flex items-center justify-center gap-3">
          <Button size="icon" variant="outline" onClick={() => setDelta((d) => d - 1)} aria-label="Decrease">
            <Minus />
          </Button>
          <span className={cn("w-20 text-center text-3xl font-extrabold tabular-nums", delta < 0 && "text-destructive")}>
            {delta > 0 ? `+${delta}` : delta}
          </span>
          <Button size="icon" variant="outline" onClick={() => setDelta((d) => d + 1)} aria-label="Increase">
            <Plus />
          </Button>
        </div>
        <Input value={reason} onChange={(e) => setReason(e.target.value)} aria-label="Reason" placeholder="Reason" />
        <DialogFooter>
          <Button onClick={() => adjust.mutate()} disabled={delta === 0 || !reason.trim() || adjust.isPending}>
            {adjust.isPending && <Loader2 className="animate-spin" />}
            Apply {delta > 0 ? `+${delta}` : delta}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function ChooseStore({ what }: { what: string }) {
  return <p className="rounded-xl border border-dashed p-6 text-center text-sm text-muted-foreground">Choose a store in the top bar to see its {what}.</p>;
}
