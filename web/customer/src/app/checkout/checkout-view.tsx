"use client";

import { useMutation, useQuery } from "@tanstack/react-query";
import { CheckCircle2, Loader2, MapPin, Plus, ShieldCheck } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import { toast } from "sonner";
import { AddressDialog } from "@/components/address-dialog";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { api, ApiError, newIdempotencyKey } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useCart } from "@/lib/cart";
import { rupees } from "@/lib/format";
import { useLocation } from "@/lib/location";
import { useIsClient } from "@/lib/persisted";
import { deliveryFee } from "@/lib/pricing";
import type { Address, Order, Serviceability } from "@/lib/types";
import { cn } from "@/lib/utils";

export function CheckoutView() {
  const isClient = useIsClient();
  const { user, openLogin } = useAuth();
  const { location, storeId, setPickerOpen } = useLocation();
  const { cart, isLoading: cartLoading, clear: clearCart } = useCart();
  const router = useRouter();
  const [addressId, setAddressId] = useState<string | null>(null);
  const [addOpen, setAddOpen] = useState(false);
  // One Idempotency-Key per checkout attempt: retries and double clicks reuse it.
  const [idemKey] = useState(newIdempotencyKey);

  const addresses = useQuery({
    queryKey: ["addresses", user?.id],
    queryFn: () => api<{ addresses: Address[] }>("/v1/me/addresses").then((r) => r.addresses),
    enabled: !!user,
  });
  const list = useMemo(() => addresses.data ?? [], [addresses.data]);
  const selected = list.find((a) => a.id === addressId) ?? list.at(-1) ?? null;

  // Only addresses this store delivers to can be used with this cart.
  const coverage = useQuery({
    queryKey: ["serviceability", selected?.lat, selected?.lng],
    queryFn: () => api<Serviceability>(`/v1/serviceability?lat=${selected!.lat}&lng=${selected!.lng}`),
    enabled: !!selected,
  });
  const servedHere = coverage.data?.serviceable && coverage.data.store?.id === storeId;

  const placeOrder = useMutation({
    mutationFn: () =>
      api<Order>("/v1/orders", {
        method: "POST",
        idempotencyKey: idemKey,
        json: {
          store_id: storeId,
          address_id: selected!.id,
          items: (cart?.items ?? []).map((l) => ({ product_id: l.product_id, qty: l.qty })),
        },
      }),
    meta: { silent: true },
    onSuccess: async (order) => {
      // The cart's job is done; the order service owns these items now.
      await clearCart().catch(() => undefined);
      router.push(`/orders/${order.id}`);
    },
    onError: (err) => {
      if (err instanceof ApiError && err.kind === "store-mismatch") {
        toast.error("That address is served by a different store. Change your location to match it.");
      } else {
        toast.error(err instanceof Error ? err.message : "Couldn't place your order");
      }
    },
  });

  if (!isClient || cartLoading) {
    return <Skeleton className="mx-auto h-96 max-w-4xl rounded-3xl" />;
  }
  if (!user) {
    return (
      <Empty emoji="🔐" title="Sign in to check out" action={<Button onClick={() => openLogin()}>Sign in</Button>} />
    );
  }
  if (!location || !storeId) {
    return (
      <Empty emoji="📍" title="Choose a delivery location first" action={<Button onClick={() => setPickerOpen(true)}>Set location</Button>} />
    );
  }
  if (!cart || cart.items.length === 0) {
    return (
      <Empty
        emoji="🧺"
        title="Your cart is empty"
        action={
          <Button asChild>
            <Link href="/">Browse the store</Link>
          </Button>
        }
      />
    );
  }

  const fee = deliveryFee(cart.subtotal_paise);
  const total = cart.subtotal_paise + fee;
  const shortages = cart.items.filter((l) => l.available < l.qty);

  return (
    <div className="mx-auto grid max-w-5xl gap-6 lg:grid-cols-[1fr_22rem]">
      <div className="flex flex-col gap-6">
        <section className="rounded-2xl border bg-card p-4">
          <div className="mb-3 flex items-center justify-between">
            <h2 className="text-lg font-extrabold">Delivery address</h2>
            <Button variant="outline" size="sm" onClick={() => setAddOpen(true)}>
              <Plus /> Add new
            </Button>
          </div>
          {addresses.isLoading ? (
            <Skeleton className="h-20" />
          ) : list.length === 0 ? (
            <button type="button" onClick={() => setAddOpen(true)} className="flex w-full items-center gap-3 rounded-xl border border-dashed p-4 text-left hover:bg-muted">
              <MapPin className="text-fizz" />
              <span>
                <b>Add an address</b>
                <span className="block text-sm text-muted-foreground">So the rider knows exactly where to come</span>
              </span>
            </button>
          ) : (
            <div className="flex flex-col gap-2" role="radiogroup" aria-label="Delivery address">
              {list.map((a) => (
                <button
                  key={a.id}
                  type="button"
                  role="radio"
                  aria-checked={selected?.id === a.id}
                  onClick={() => setAddressId(a.id)}
                  className={cn(
                    "flex items-start gap-3 rounded-xl border p-3 text-left transition-colors hover:bg-muted",
                    selected?.id === a.id && "border-primary bg-accent/60",
                  )}
                >
                  {selected?.id === a.id ? <CheckCircle2 className="mt-0.5 size-5 shrink-0 text-primary" /> : <MapPin className="mt-0.5 size-5 shrink-0 text-muted-foreground" />}
                  <span className="min-w-0">
                    <b>{a.label}</b>
                    <span className="block truncate text-sm text-muted-foreground">{a.line}</span>
                  </span>
                </button>
              ))}
            </div>
          )}
          {selected && coverage.data && !servedHere && (
            <p className="mt-3 rounded-lg bg-fizz-soft px-3 py-2 text-sm" role="alert">
              {coverage.data.serviceable
                ? `This address is served by our ${coverage.data.store?.name} store, but your cart is from ${location.service.store?.name}. Pick another address or change your location.`
                : "We don't deliver to this address yet."}
            </p>
          )}
        </section>

        <section className="rounded-2xl border bg-card p-4">
          <h2 className="mb-3 text-lg font-extrabold">
            {cart.item_count} item{cart.item_count === 1 ? "" : "s"} from {location.service.store?.name}
          </h2>
          <ul className="flex flex-col divide-y">
            {cart.items.map((l) => (
              <li key={l.product_id} className="flex items-center gap-3 py-2.5">
                <span className="flex size-11 items-center justify-center rounded-lg bg-muted text-2xl">{l.emoji}</span>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-semibold">{l.name}</span>
                  <span className="text-xs text-muted-foreground">
                    {l.unit} × {l.qty}
                  </span>
                  {l.available < l.qty && <span className="block text-xs font-medium text-fizz">Only {l.available} left: reduce the quantity</span>}
                </span>
                <span className="text-sm font-bold">{rupees(l.line_total_paise)}</span>
              </li>
            ))}
          </ul>
        </section>
      </div>

      <aside className="flex flex-col gap-3 lg:sticky lg:top-24 lg:self-start">
        <div className="rounded-2xl border bg-card p-4 text-sm">
          <h2 className="mb-3 text-lg font-extrabold">Bill details</h2>
          <Line label="Items total" value={rupees(cart.subtotal_paise)} />
          {cart.mrp_total_paise > cart.subtotal_paise && <Line label="Savings" value={`-${rupees(cart.mrp_total_paise - cart.subtotal_paise)}`} className="text-success" />}
          <Line label="Delivery fee" value={fee ? rupees(fee) : "FREE"} />
          <Separator className="my-2" />
          <Line label="To pay" value={rupees(total)} className="text-base font-extrabold" />
        </div>
        <Button
          size="lg"
          className="h-12 rounded-xl text-base font-bold"
          disabled={!selected || !servedHere || shortages.length > 0 || placeOrder.isPending}
          onClick={() => placeOrder.mutate()}
        >
          {placeOrder.isPending ? <Loader2 className="animate-spin" /> : null}
          Place order · {rupees(total)}
        </Button>
        <p className="flex items-center justify-center gap-1.5 text-xs text-muted-foreground">
          <ShieldCheck className="size-3.5" /> Sandbox payments. No real money moves.
        </p>
      </aside>

      <AddressDialog open={addOpen} onOpenChange={setAddOpen} onCreated={(a) => setAddressId(a.id)} />
    </div>
  );
}

function Line({ label, value, className }: { label: string; value: string; className?: string }) {
  return (
    <div className={cn("flex justify-between py-1", className)}>
      <span className="text-muted-foreground">{label}</span>
      <span>{value}</span>
    </div>
  );
}

function Empty({ emoji, title, action }: { emoji: string; title: string; action: React.ReactNode }) {
  return (
    <div className="mx-auto flex max-w-md flex-col items-center gap-3 rounded-3xl border bg-card px-6 py-14 text-center">
      <span className="text-5xl" aria-hidden="true">
        {emoji}
      </span>
      <h1 className="text-xl font-extrabold">{title}</h1>
      {action}
    </div>
  );
}
