"use client";

import { useMutation, useQuery } from "@tanstack/react-query";
import {
  BadgePercent,
  Banknote,
  Bike,
  Check,
  ChevronRight,
  CircleAlert,
  Info,
  Loader2,
  MapPin,
  Pencil,
  Plus,
  ShieldCheck,
  Smartphone,
  Ticket,
  Timer,
} from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo, useState, type ReactNode } from "react";
import { toast } from "sonner";
import { AddressDialog } from "@/components/address-dialog";
import { AddToCart } from "@/components/product-card";
import { ProductRail } from "@/components/product-grid";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { useIdempotencyKey } from "@/hooks/use-idempotency-key";
import { api, ApiError } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { useCart } from "@/lib/cart";
import { rupees } from "@/lib/format";
import { useLocation } from "@/lib/location";
import { createPersistedStore, useIsClient, usePersisted } from "@/lib/persisted";
import { useBestsellers, useCheckoutOptions, useQuote } from "@/lib/queries";
import { BillCard, formatAddress } from "@/components/bill-card";
import type { Address, Bill, Order, PaymentMethod, Serviceability } from "@/lib/types";
import { cn } from "@/lib/utils";

const lastAddress = createPersistedStore<string | null>("squirtle.last-address", null);

export function CheckoutView() {
  const isClient = useIsClient();
  const { user, openLogin } = useAuth();
  const { location, storeId, setPickerOpen } = useLocation();
  const { cart, isLoading: cartLoading, clear: clearCart } = useCart();
  const router = useRouter();
  const options = useCheckoutOptions();
  const bestsellers = useBestsellers();
  const savedAddressId = usePersisted(lastAddress);

  const [couponInput, setCouponInput] = useState("");
  const [coupon, setCoupon] = useState("");
  const [tip, setTip] = useState(0);
  const [customTip, setCustomTip] = useState("");
  const [instructions, setInstructions] = useState<string[]>([]);
  const [note, setNote] = useState("");
  const [method, setMethod] = useState<PaymentMethod>("online");
  const [addressOpen, setAddressOpen] = useState(false);
  const [editing, setEditing] = useState<Address | null>(null);
  const [formOpen, setFormOpen] = useState(false);
  const [idemKey, renewIdemKey] = useIdempotencyKey();

  const addresses = useQuery({
    queryKey: ["addresses", user?.id],
    queryFn: () => api<{ addresses: Address[] }>("/v1/me/addresses").then((r) => r.addresses),
    enabled: !!user,
  });
  const list = useMemo(() => addresses.data ?? [], [addresses.data]);
  const selected = list.find((a) => a.id === savedAddressId) ?? list.at(-1) ?? null;

  // Only addresses this store delivers to can be used with this cart.
  const coverage = useQuery({
    queryKey: ["serviceability", selected?.lat, selected?.lng],
    queryFn: () => api<Serviceability>(`/v1/serviceability?lat=${selected!.lat}&lng=${selected!.lng}`),
    enabled: !!selected,
  });
  const servedHere = !!coverage.data?.serviceable && coverage.data.store?.id === storeId;

  const items = cart?.items ?? [];
  const quote = useQuote(items, coupon, tip);
  const bill = quote.data?.bill;
  const couponError = coupon && quote.data?.coupon_error ? quote.data.coupon_error : null;

  const placeOrder = useMutation({
    mutationFn: () =>
      api<Order>("/v1/orders", {
        method: "POST",
        idempotencyKey: idemKey,
        json: {
          store_id: storeId,
          address_id: selected!.id,
          items: items.map((l) => ({ product_id: l.product_id, qty: l.qty })),
          coupon_code: bill?.coupon_code ?? "",
          tip_paise: tip,
          payment_method: method,
          instructions,
          delivery_note: note.trim(),
        },
      }),
    meta: { silent: true },
    onSuccess: async (order) => {
      // The cart's job is done; the order service owns these items now.
      await clearCart().catch(() => undefined);
      router.push(method === "online" ? `/orders/${order.id}?pay=1` : `/orders/${order.id}`);
    },
    onError: (err) => {
      renewIdemKey(err);
      if (err instanceof ApiError && err.kind === "store-mismatch") {
        toast.error("That address is served by a different store. Change your location to match it.");
      } else if (err instanceof ApiError && err.kind === "idempotency-key-reused") {
        toast.error("Your last try may have gone through. Look at your orders before you place this one.");
      } else {
        toast.error(err instanceof Error ? err.message : "Couldn't place your order");
      }
    },
  });

  if (!isClient || cartLoading) {
    return <Skeleton className="mx-auto h-96 max-w-5xl rounded-3xl" />;
  }
  if (!user) {
    return <Empty emoji="🔐" title="Sign in to check out" action={<Button onClick={() => openLogin()}>Sign in</Button>} />;
  }
  if (!location || !storeId) {
    return <Empty emoji="📍" title="Choose a delivery location first" action={<Button onClick={() => setPickerOpen(true)}>Set location</Button>} />;
  }
  if (!cart || items.length === 0) {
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

  const shortages = items.filter((l) => l.available < l.qty);
  const inCart = new Set(items.map((l) => l.product_id));
  const suggestions = (bestsellers.data ?? []).filter((p) => !inCart.has(p.id)).slice(0, 10);
  const blocked = !selected || !servedHere || shortages.length > 0 || !bill || quote.isFetching;
  const fees = options.data?.fees;

  return (
    <div className="mx-auto grid max-w-6xl gap-6 pb-24 lg:grid-cols-[1fr_24rem] lg:pb-0">
      <div className="flex min-w-0 flex-col gap-4">
        <section className="rounded-2xl border bg-card p-4">
          <div className="mb-3 flex items-center gap-3">
            <span className="flex size-11 items-center justify-center rounded-xl bg-accent text-primary">
              <Timer className="size-6" />
            </span>
            <span>
              <b className="block text-lg leading-tight">Delivery in {location.service.eta_minutes} minutes</b>
              <span className="text-sm text-muted-foreground">
                Shipment of {cart.item_count} item
                {cart.item_count === 1 ? "" : "s"} from {location.service.store?.name}
              </span>
            </span>
          </div>
          <ul className="flex flex-col divide-y">
            {items.map((l) => (
              <li key={l.product_id} className="flex items-center gap-3 py-3">
                <Link href={`/product/${l.product_id}`} className="flex size-14 shrink-0 items-center justify-center rounded-xl bg-muted text-3xl">
                  {l.emoji}
                </Link>
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-semibold">{l.name}</span>
                  <span className="text-xs text-muted-foreground">{l.unit}</span>
                  {l.available < l.qty && <span className="block text-xs font-medium text-fizz">Only {l.available} left: reduce the quantity</span>}
                </span>
                <AddToCart product={{ ...l, id: l.product_id }} available={l.available} />
                <span className="w-16 text-right leading-tight">
                  <b className="block text-sm">{rupees(l.line_total_paise)}</b>
                  {l.mrp_paise > l.price_paise && <span className="text-xs text-muted-foreground line-through">{rupees(l.mrp_paise * l.qty)}</span>}
                </span>
              </li>
            ))}
          </ul>
        </section>

        {bill && <DeliveryNudge bill={bill} freeAbove={fees?.free_delivery_above_paise} />}

        {suggestions.length > 0 && (
          <section aria-labelledby="also-like">
            <h2 id="also-like" className="mb-2 font-extrabold">
              You might also like
            </h2>
            <ProductRail products={suggestions} />
          </section>
        )}

        <Card title="Coupons & offers" icon={<BadgePercent className="size-5" />}>
          {bill?.coupon_code ? (
            <div className="flex items-center justify-between rounded-xl border border-success/40 bg-success-soft px-3 py-2">
              <span className="flex items-center gap-2 text-sm">
                <Check className="size-4 text-success" />
                <span>
                  <b>{bill.coupon_code}</b> applied: you save <b>{rupees(bill.coupon_discount_paise)}</b>
                </span>
              </span>
              <Button variant="ghost" size="sm" onClick={() => setCoupon("")}>
                Remove
              </Button>
            </div>
          ) : (
            <>
              {couponError && (
                <p className="mb-2 flex items-center justify-between gap-2 rounded-lg bg-fizz-soft px-3 py-2 text-sm" role="alert">
                  <span>
                    <b>{coupon}</b>: {couponError}
                  </span>
                  <Button variant="ghost" size="sm" onClick={() => setCoupon("")}>
                    Dismiss
                  </Button>
                </p>
              )}
              <form
                className="flex gap-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (couponInput.trim()) setCoupon(couponInput.trim().toUpperCase());
                }}
              >
                <Input
                  value={couponInput}
                  onChange={(e) => setCouponInput(e.target.value)}
                  placeholder="Enter coupon code"
                  aria-label="Coupon code"
                  className="uppercase"
                />
                <Button type="submit" variant="outline" disabled={!couponInput.trim()}>
                  Apply
                </Button>
              </form>
            </>
          )}
          <ul className="mt-3 flex flex-col gap-2">
            {(quote.data?.offers ?? []).map((o) => (
              <li key={o.code} className={cn("flex items-start gap-3 rounded-xl border p-3", !o.applicable && "opacity-70")}>
                <Ticket className="mt-0.5 size-5 shrink-0 text-primary" />
                <span className="min-w-0 flex-1">
                  <b className="block text-sm">{o.title}</b>
                  <span className="block text-xs text-muted-foreground">
                    {o.description}. Code <span className="font-mono font-semibold">{o.code}</span>
                  </span>
                  {o.applicable ? (
                    <span className="text-xs font-semibold text-success">Save {rupees(o.saving_paise)} on this order</span>
                  ) : (
                    <span className="text-xs text-fizz">{o.reason}</span>
                  )}
                </span>
                <Button
                  size="sm"
                  variant={bill?.coupon_code === o.code ? "secondary" : "outline"}
                  disabled={!o.applicable}
                  onClick={() => setCoupon(bill?.coupon_code === o.code ? "" : o.code)}
                >
                  {bill?.coupon_code === o.code ? "Remove" : "Apply"}
                </Button>
              </li>
            ))}
          </ul>
        </Card>

        <Card title="Delivery instructions" icon={<Bike className="size-5" />}>
          <div className="flex flex-wrap gap-2" role="group" aria-label="Delivery instructions">
            {(options.data?.instructions ?? []).map((i) => {
              const on = instructions.includes(i.id);
              return (
                <button
                  key={i.id}
                  type="button"
                  aria-pressed={on}
                  onClick={() => setInstructions(on ? instructions.filter((x) => x !== i.id) : [...instructions, i.id])}
                  className={cn(
                    "rounded-full border px-3 py-1.5 text-sm transition-colors",
                    on ? "border-primary bg-accent font-semibold text-accent-foreground" : "hover:bg-muted",
                  )}
                >
                  {i.label}
                </button>
              );
            })}
          </div>
          <Textarea
            className="mt-3"
            value={note}
            maxLength={options.data?.max_delivery_note ?? 140}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Anything else for the rider? For example: gate 2, call when you reach"
            aria-label="Note for the rider"
          />
        </Card>

        <Card title="Tip your delivery partner" icon={<span aria-hidden="true">🛵</span>}>
          <p className="mb-3 text-sm text-muted-foreground">Your kindness means a lot. 100% of your tip goes directly to your rider.</p>
          <div className="flex flex-wrap items-center gap-2">
            {(options.data?.tip_choices_paise ?? [2000, 3000, 5000]).map((t) => (
              <button
                key={t}
                type="button"
                aria-pressed={tip === t && !customTip}
                onClick={() => {
                  setCustomTip("");
                  setTip(tip === t ? 0 : t);
                }}
                className={cn(
                  "rounded-full border px-4 py-1.5 text-sm font-semibold",
                  tip === t && !customTip ? "border-primary bg-accent text-accent-foreground" : "hover:bg-muted",
                )}
              >
                {rupees(t)}
              </button>
            ))}
            <Input
              inputMode="numeric"
              placeholder="Custom ₹"
              aria-label="Custom tip in rupees"
              className="h-9 w-28"
              value={customTip}
              onChange={(e) => {
                const v = e.target.value.replace(/\D/g, "");
                const paise = Math.min(Number(v) * 100, options.data?.max_tip_paise ?? 20000);
                setCustomTip(v && String(paise / 100));
                setTip(paise);
              }}
            />
          </div>
        </Card>
      </div>

      <aside className="flex flex-col gap-4 lg:sticky lg:top-24 lg:self-start">
        <BillCard bill={bill} fees={fees} />

        <section className="rounded-2xl border bg-card p-4">
          <div className="flex items-start gap-3">
            <MapPin className="mt-0.5 size-5 shrink-0 text-primary" />
            <span className="min-w-0 flex-1">
              {addresses.isLoading ? (
                <Skeleton className="h-10" />
              ) : selected ? (
                <>
                  <b className="block text-sm">Delivering to {selected.label}</b>
                  <span className="line-clamp-2 text-xs text-muted-foreground">{formatAddress(selected)}</span>
                </>
              ) : (
                <b className="block text-sm">Add a delivery address</b>
              )}
            </span>
            <Button variant="outline" size="sm" onClick={() => (selected ? setAddressOpen(true) : setFormOpen(true))}>
              {selected ? "Change" : "Add"}
            </Button>
          </div>
          {selected && coverage.data && !servedHere && (
            <p className="mt-3 flex gap-2 rounded-lg bg-fizz-soft px-3 py-2 text-sm" role="alert">
              <CircleAlert className="mt-0.5 size-4 shrink-0 text-fizz" />
              {coverage.data.serviceable
                ? `This address is served by our ${coverage.data.store?.name} store, but your cart is from ${location.service.store?.name}. Pick another address or change your location.`
                : "We don't deliver to this address yet."}
            </p>
          )}
        </section>

        <section className="rounded-2xl border bg-card p-4" aria-labelledby="pay-heading">
          <h2 id="pay-heading" className="mb-3 font-extrabold">
            Payment method
          </h2>
          <div className="flex flex-col gap-2" role="radiogroup" aria-label="Payment method">
            <PayOption
              checked={method === "online"}
              onSelect={() => setMethod("online")}
              icon={<Smartphone className="size-5" />}
              title="Pay online"
              sub="UPI, debit or credit card, net banking"
            />
            <PayOption
              checked={method === "cod"}
              onSelect={() => setMethod("cod")}
              icon={<Banknote className="size-5" />}
              title="Cash on delivery"
              sub="Pay the rider in cash when your order arrives"
            />
          </div>
        </section>

        <div className="fixed inset-x-0 bottom-0 z-30 border-t bg-background/95 p-3 backdrop-blur lg:static lg:border-0 lg:bg-transparent lg:p-0">
          <Button
            size="lg"
            className="h-13 w-full justify-between rounded-xl text-base font-bold"
            disabled={blocked || placeOrder.isPending}
            onClick={() => placeOrder.mutate()}
          >
            <span className="flex flex-col items-start text-sm leading-tight">
              <span>{bill ? rupees(bill.total_paise) : "..."}</span>
              <span className="text-xs font-medium opacity-80">TOTAL</span>
            </span>
            <span className="flex items-center gap-1">
              {placeOrder.isPending && <Loader2 className="animate-spin" />}
              {method === "cod" ? "Place order" : "Proceed to pay"} <ChevronRight />
            </span>
          </Button>
        </div>

        <div className="rounded-2xl border bg-card p-4 text-xs text-muted-foreground">
          <b className="mb-1 block text-sm text-foreground">Cancellation policy</b>
          You can cancel until the store packs your order, and anything you paid is refunded. Once packed, the order is on its way and can no longer be
          cancelled.
        </div>
        <p className="flex items-center justify-center gap-1.5 text-xs text-muted-foreground">
          <ShieldCheck className="size-3.5" /> Sandbox payments. No real money moves.
        </p>
      </aside>

      <Dialog open={addressOpen} onOpenChange={setAddressOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle>Select delivery address</DialogTitle>
            <DialogDescription>Your cart is from {location.service.store?.name}. Pick an address it delivers to.</DialogDescription>
          </DialogHeader>
          <Button
            variant="outline"
            className="justify-start"
            onClick={() => {
              setEditing(null);
              setFormOpen(true);
            }}
          >
            <Plus /> Add a new address
          </Button>
          <ul className="flex max-h-[50vh] flex-col gap-2 overflow-y-auto" role="radiogroup" aria-label="Saved addresses">
            {list.map((a) => (
              <li key={a.id} className={cn("flex items-start gap-3 rounded-xl border p-3", selected?.id === a.id && "border-primary bg-accent/60")}>
                <button
                  type="button"
                  role="radio"
                  aria-checked={selected?.id === a.id}
                  className="flex min-w-0 flex-1 items-start gap-3 text-left"
                  onClick={() => {
                    lastAddress.set(a.id);
                    setAddressOpen(false);
                  }}
                >
                  <MapPin className={cn("mt-0.5 size-5 shrink-0", selected?.id === a.id ? "text-primary" : "text-muted-foreground")} />
                  <span className="min-w-0">
                    <b className="block text-sm">{a.label}</b>
                    <span className="line-clamp-2 text-xs text-muted-foreground">{formatAddress(a)}</span>
                  </span>
                </button>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={`Edit ${a.label} address`}
                  onClick={() => {
                    setEditing(a);
                    setFormOpen(true);
                  }}
                >
                  <Pencil />
                </Button>
              </li>
            ))}
          </ul>
        </DialogContent>
      </Dialog>

      <AddressDialog
        open={formOpen}
        onOpenChange={setFormOpen}
        address={editing}
        onSaved={(a) => {
          lastAddress.set(a.id);
          setAddressOpen(false);
        }}
      />
    </div>
  );
}

function DeliveryNudge({ bill, freeAbove }: { bill: Bill; freeAbove?: number }) {
  if (bill.small_cart_gap_paise > 0) {
    return (
      <div className="flex items-center gap-2 rounded-2xl bg-fizz-soft px-4 py-3 text-sm">
        <Info className="size-4 shrink-0 text-fizz" />
        <span>
          Add items worth <b>{rupees(bill.small_cart_gap_paise)}</b> more to avoid the small cart charge
        </span>
      </div>
    );
  }
  if (bill.free_delivery_gap_paise > 0 && freeAbove) {
    const pct = Math.min(100, Math.round((bill.item_total_paise / freeAbove) * 100));
    return (
      <div className="rounded-2xl border bg-card px-4 py-3 text-sm">
        <p>
          Add <b>{rupees(bill.free_delivery_gap_paise)}</b> more to get <b>free delivery</b>
        </p>
        <div className="mt-2 h-2 overflow-hidden rounded-full bg-muted" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
          <div className="h-full rounded-full bg-primary transition-all" style={{ width: `${pct}%` }} />
        </div>
      </div>
    );
  }
  return (
    <div className="rounded-2xl bg-success-soft px-4 py-3 text-sm">
      🎉 Yay! You got <b>free delivery</b> on this order
    </div>
  );
}

function Card({ title, icon, children }: { title: string; icon: ReactNode; children: ReactNode }) {
  return (
    <section className="rounded-2xl border bg-card p-4">
      <h2 className="mb-3 flex items-center gap-2 font-extrabold">
        <span className="text-primary">{icon}</span>
        {title}
      </h2>
      {children}
    </section>
  );
}

function PayOption({ checked, onSelect, icon, title, sub }: { checked: boolean; onSelect: () => void; icon: ReactNode; title: string; sub: string }) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={checked}
      onClick={onSelect}
      className={cn("flex items-center gap-3 rounded-xl border p-3 text-left transition-colors hover:bg-muted", checked && "border-primary bg-accent/60")}
    >
      <span className="flex size-10 items-center justify-center rounded-lg bg-muted text-primary">{icon}</span>
      <span className="min-w-0 flex-1">
        <b className="block text-sm">{title}</b>
        <span className="text-xs text-muted-foreground">{sub}</span>
      </span>
      <span
        className={cn(
          "flex size-5 items-center justify-center rounded-full border-2",
          checked ? "border-primary bg-primary text-primary-foreground" : "border-border",
        )}
      >
        {checked && <Check className="size-3" />}
      </span>
    </button>
  );
}

function Empty({ emoji, title, action }: { emoji: string; title: string; action: ReactNode }) {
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
