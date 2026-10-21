"use client";

import { useQuery, useQueryClient } from "@tanstack/react-query";
import { CheckCircle2, ExternalLink, TriangleAlert, Zap } from "lucide-react";
import type { ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { Skeleton } from "@/components/ui/skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { api } from "@/lib/api";
import { rupees, shortId } from "@/lib/format";
import { useLive } from "@/lib/live";
import type { DeadLetter, Hold, HoldStats, OpsOrder, StuckTask } from "@/lib/types";
import { cn } from "@/lib/utils";

const JAEGER = process.env.NEXT_PUBLIC_JAEGER_URL ?? "http://localhost:16686";

const STATES = ["CREATED", "STOCK_RESERVED", "PAYMENT_PENDING", "PAID", "PICKING", "PACKED", "RIDER_ASSIGNED", "OUT_FOR_DELIVERY", "DELIVERED", "PAYMENT_FAILED", "CANCELLED"];

function useOps<T>(key: string, path: string) {
  return useQuery({ queryKey: ["sys", key], queryFn: () => api<T>(path), refetchInterval: 5000 });
}

function TraceLink({ id }: { id: string | null }) {
  if (!id) return <span className="text-muted-foreground">—</span>;
  return (
    <a href={`${JAEGER}/trace/${id}`} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 font-mono text-xs text-primary hover:underline">
      {id.slice(0, 8)} <ExternalLink className="size-3" />
    </a>
  );
}

function Card({ title, children, action, tone }: { title: string; children: ReactNode; action?: ReactNode; tone?: "ok" | "bad" }) {
  return (
    <section className={cn("flex flex-col gap-3 rounded-2xl border bg-card p-4", tone === "bad" && "border-destructive/50")}>
      <header className="flex items-center justify-between gap-2">
        <h2 className="font-bold">{title}</h2>
        {action}
      </header>
      {children}
    </section>
  );
}

function Health({ ok, label }: { ok: boolean; label: string }) {
  return (
    <span className={cn("inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-semibold", ok ? "bg-success-soft text-success" : "bg-destructive/10 text-destructive")}>
      {ok ? <CheckCircle2 className="size-3.5" /> : <TriangleAlert className="size-3.5" />} {label}
    </span>
  );
}

export function SystemView() {
  const qc = useQueryClient();
  const stats = useOps<{ by_status: Record<string, number>; pending_saga_tasks: number; payment_breaker: string }>("stats", "/v1/ops/orders/stats");
  const holds = useOps<{ stats: HoldStats; balanced: boolean }>("holds", "/v1/ops/holds/stats");
  const stuckHolds = useOps<{ holds: Hold[] }>("stuck-holds", "/v1/ops/holds?stuck=true");
  const reconcile = useOps<{ ok: boolean; stock_mismatches: unknown[] }>("reconcile", "/v1/ops/inventory/reconcile");
  const riders = useOps<{ ok: boolean; violations: { rider_id: string; problem: string }[] }>("riders-check", "/v1/ops/riders/check");
  const sagas = useOps<{ stuck_tasks: StuckTask[] }>("sagas", "/v1/ops/sagas");
  const dlq = useOps<{ dead_letters: DeadLetter[]; total: number }>("dlq", "/v1/ops/dlq?limit=50");
  const orders = useOps<{ orders: OpsOrder[] }>("orders", "/v1/ops/orders?limit=15");
  const payments = useOps<{ captured_paise: number; refunded_paise: number; webhooks_seen: number; webhooks_not_applied: number; intents_charged_twice: number; over_refunded: number }>(
    "payments",
    "/v1/ops/payments/totals",
  );
  useLive((e) => {
    if (e.type === "DeadLetter") qc.invalidateQueries({ queryKey: ["sys", "dlq"] });
    if (e.type === "OrderStatusChanged") qc.invalidateQueries({ queryKey: ["sys", "stats"] });
  });

  const max = Math.max(1, ...Object.values(stats.data?.by_status ?? {}));
  const breaker = stats.data?.payment_breaker ?? "unknown";

  return (
    <div className="flex flex-col gap-4">
      <h1 className="text-2xl font-extrabold">System</h1>
      <div className="flex flex-wrap gap-2">
        {holds.data && <Health ok={holds.data.balanced && holds.data.stats.stuck === 0} label={`Holds ${holds.data.balanced ? "balanced" : "UNBALANCED"} · ${holds.data.stats.stuck} stuck`} />}
        {reconcile.data && <Health ok={reconcile.data.ok} label={reconcile.data.ok ? "Stock reconciles" : `${reconcile.data.stock_mismatches.length} stock mismatches`} />}
        {riders.data && <Health ok={riders.data.ok} label={riders.data.ok ? "No rider on two orders" : `${riders.data.violations.length} rider violations`} />}
        {payments.data && <Health ok={payments.data.intents_charged_twice === 0 && payments.data.over_refunded === 0} label="No double charges" />}
        <span className={cn("inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-semibold", breaker === "closed" ? "bg-success-soft text-success" : "bg-fizz-soft text-fizz")}>
          <Zap className="size-3.5" /> Payment breaker: {breaker}
        </span>
      </div>

      <div className="grid gap-4 xl:grid-cols-2">
        <Card title="Orders by saga state" action={<Badge variant="secondary">{stats.data?.pending_saga_tasks ?? 0} saga tasks pending</Badge>}>
          {!stats.data ? (
            <Skeleton className="h-60" />
          ) : (
            <ul className="flex flex-col gap-1.5">
              {STATES.map((s) => {
                const n = stats.data.by_status[s] ?? 0;
                const bad = s === "PAYMENT_FAILED" || s === "CANCELLED";
                return (
                  <li key={s} className="grid grid-cols-[9.5rem_1fr_2.5rem] items-center gap-2 text-sm">
                    <span className="truncate text-muted-foreground">{s.replaceAll("_", " ").toLowerCase()}</span>
                    <span className="h-3 overflow-hidden rounded-full bg-muted">
                      <span className={cn("block h-full rounded-full", bad ? "bg-destructive/70" : s === "DELIVERED" ? "bg-success" : "bg-primary")} style={{ width: `${(n / max) * 100}%` }} />
                    </span>
                    <span className="text-right font-semibold tabular-nums">{n}</span>
                  </li>
                );
              })}
            </ul>
          )}
        </Card>

        <Card title="Holds & money">
          {holds.data && payments.data ? (
            <div className="grid grid-cols-2 gap-3 text-sm sm:grid-cols-3">
              <Stat label="Holds total" value={holds.data.stats.total} />
              <Stat label="Active" value={holds.data.stats.active} />
              <Stat label="Converted" value={holds.data.stats.converted} />
              <Stat label="Released" value={holds.data.stats.released} />
              <Stat label="Captured" value={rupees(payments.data.captured_paise)} />
              <Stat label="Refunded" value={rupees(payments.data.refunded_paise)} />
              <Stat label="Webhook events" value={payments.data.webhooks_seen} />
              <Stat label="Stale webhooks ignored" value={payments.data.webhooks_not_applied} />
              <Stat label="Charged twice" value={payments.data.intents_charged_twice} bad={payments.data.intents_charged_twice > 0} />
            </div>
          ) : (
            <Skeleton className="h-40" />
          )}
          <p className="text-xs text-muted-foreground">Invariant: total = active + converted + released. Every hold ends converted or released.</p>
        </Card>
      </div>

      <Card title="Stuck sagas" tone={sagas.data?.stuck_tasks.length ? "bad" : "ok"} action={<Badge variant="secondary">{sagas.data?.stuck_tasks.length ?? 0}</Badge>}>
        {sagas.data?.stuck_tasks.length ? (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Order</TableHead>
                <TableHead>Step</TableHead>
                <TableHead>Attempts</TableHead>
                <TableHead>Last error</TableHead>
                <TableHead>Trace</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {sagas.data.stuck_tasks.map((t) => (
                <TableRow key={t.id}>
                  <TableCell>#{shortId(t.order_id)} <span className="text-xs text-muted-foreground">{t.order_status}</span></TableCell>
                  <TableCell className="font-mono text-xs">{t.kind}</TableCell>
                  <TableCell>{t.attempts}</TableCell>
                  <TableCell className="max-w-80 truncate text-xs text-muted-foreground">{t.last_error ?? "waiting"}</TableCell>
                  <TableCell><TraceLink id={t.trace_id} /></TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <p className="text-sm text-muted-foreground">No saga step is retrying or waiting. Retries show up here (for example while payment is down).</p>
        )}
      </Card>

      <Card title="Stuck holds" tone={stuckHolds.data?.holds.length ? "bad" : "ok"}>
        {stuckHolds.data?.holds.length ? (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>Order</TableHead>
                <TableHead>Store</TableHead>
                <TableHead>Expired at</TableHead>
                <TableHead>Trace</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {stuckHolds.data.holds.map((h) => (
                <TableRow key={h.id}>
                  <TableCell>#{shortId(h.order_id)}</TableCell>
                  <TableCell>{h.store_id}</TableCell>
                  <TableCell>{h.expires_at ? new Date(h.expires_at).toLocaleTimeString() : "—"}</TableCell>
                  <TableCell><TraceLink id={h.trace_id} /></TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <p className="text-sm text-muted-foreground">No active hold is past its TTL: the sweeper is keeping up.</p>
        )}
      </Card>

      <Card title="Dead-letter queue" tone={dlq.data?.total ? "bad" : "ok"} action={<Badge variant="secondary">{dlq.data?.total ?? 0} total</Badge>}>
        {dlq.data?.dead_letters.length ? (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>When</TableHead>
                <TableHead>Consumer</TableHead>
                <TableHead>From</TableHead>
                <TableHead>Error</TableHead>
                <TableHead>Message</TableHead>
                <TableHead>Trace</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {dlq.data.dead_letters.map((d) => (
                <TableRow key={d.id}>
                  <TableCell className="text-xs">{new Date(d.received_at).toLocaleTimeString()}</TableCell>
                  <TableCell className="font-mono text-xs">{d.consumer_group}</TableCell>
                  <TableCell className="text-xs">
                    {d.original_topic} p{d.original_partition}@{d.original_offset}
                  </TableCell>
                  <TableCell className="max-w-64 truncate text-xs text-destructive">{d.error}</TableCell>
                  <TableCell className="max-w-48 truncate font-mono text-xs text-muted-foreground">{d.value}</TableCell>
                  <TableCell><TraceLink id={d.trace_id} /></TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : (
          <p className="text-sm text-muted-foreground">No dead letters. Poison messages land here after retries (try tests/chaos/poison-message.sh).</p>
        )}
      </Card>

      <Card title="Recent orders">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Order</TableHead>
              <TableHead>Store</TableHead>
              <TableHead>Status</TableHead>
              <TableHead className="text-right">Total</TableHead>
              <TableHead>Trace</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {(orders.data?.orders ?? []).map((o) => (
              <TableRow key={o.id}>
                <TableCell>#{shortId(o.id)}</TableCell>
                <TableCell>{o.store.name}</TableCell>
                <TableCell>
                  <Badge variant={o.status === "CANCELLED" || o.status === "PAYMENT_FAILED" ? "destructive" : "secondary"}>{o.status.replaceAll("_", " ").toLowerCase()}</Badge>
                  {o.cancel_reason && <span className="ml-1 text-xs text-muted-foreground">{o.cancel_reason}</span>}
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {rupees(o.total_paise)}
                  {o.refunded_paise > 0 && <span className="block text-xs text-success">-{rupees(o.refunded_paise)}</span>}
                </TableCell>
                <TableCell><TraceLink id={o.trace_id} /></TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </Card>
    </div>
  );
}

function Stat({ label, value, bad }: { label: string; value: ReactNode; bad?: boolean }) {
  return (
    <div className="rounded-xl bg-muted/60 p-3">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className={cn("text-lg font-extrabold tabular-nums", bad && "text-destructive")}>{value}</div>
    </div>
  );
}
