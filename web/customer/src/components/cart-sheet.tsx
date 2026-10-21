"use client";

import { ArrowRight, ChevronRight, Minus, Plus, ShoppingBag, Trash2 } from "lucide-react";
import { useRouter } from "next/navigation";
import { Button } from "@/components/ui/button";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Separator } from "@/components/ui/separator";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { useCart, type CartLine } from "@/lib/cart";
import { rupees } from "@/lib/format";
import { useLocation } from "@/lib/location";
import { deliveryFee, FREE_DELIVERY_ABOVE } from "@/lib/pricing";

export function CartSheet() {
  const { cart, open, setOpen, setQty, clear } = useCart();
  const { location } = useLocation();
  const router = useRouter();
  const items = cart?.items ?? [];
  const subtotal = cart?.subtotal_paise ?? 0;
  const savings = (cart?.mrp_total_paise ?? 0) - subtotal;
  const fee = deliveryFee(subtotal);
  const shortBy = FREE_DELIVERY_ABOVE - subtotal;

  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetContent className="w-full gap-0 p-0 sm:max-w-md">
        <SheetHeader className="border-b p-4">
          <SheetTitle>My cart</SheetTitle>
          <SheetDescription>
            {location?.service.serviceable
              ? `Delivering in ${location.service.eta_minutes} minutes from ${location.service.store?.name}`
              : "Choose a delivery location to start"}
          </SheetDescription>
        </SheetHeader>

        {items.length === 0 ? (
          <div className="flex flex-1 flex-col items-center justify-center gap-3 p-8 text-center">
            <div className="flex size-20 items-center justify-center rounded-full bg-accent text-4xl">🧺</div>
            <p className="font-semibold">Your cart is empty</p>
            <p className="text-sm text-muted-foreground">Fresh groceries are a tap away.</p>
            <Button variant="outline" onClick={() => setOpen(false)}>
              Start shopping
            </Button>
          </div>
        ) : (
          <>
            <ScrollArea className="min-h-0 flex-1">
              <div className="flex flex-col gap-3 p-4">
                {shortBy > 0 ? (
                  <div className="rounded-xl bg-fizz-soft px-3 py-2 text-sm">
                    Add <b>{rupees(shortBy)}</b> more for free delivery
                  </div>
                ) : (
                  <div className="rounded-xl bg-success-soft px-3 py-2 text-sm">🎉 You unlocked free delivery</div>
                )}
                <ul className="flex flex-col divide-y rounded-xl border bg-card">
                  {items.map((l) => (
                    <CartRow key={l.product_id} line={l} onQty={(q) => setQty({ ...l, id: l.product_id }, q)} />
                  ))}
                </ul>
                <div className="rounded-xl border bg-card p-3 text-sm">
                  <p className="mb-2 font-bold">Bill details</p>
                  <Row label="Items total" value={rupees(subtotal)} />
                  {savings > 0 && <Row label="You save" value={`-${rupees(savings)}`} className="text-success" />}
                  <Row label="Delivery fee" value={fee === 0 ? "FREE" : rupees(fee)} />
                  <Separator className="my-2" />
                  <Row label="Grand total" value={rupees(subtotal + fee)} className="text-base font-bold" />
                </div>
                <button type="button" onClick={() => clear()} className="flex items-center gap-1 self-start text-xs text-muted-foreground hover:text-destructive">
                  <Trash2 className="size-3.5" /> Clear cart
                </button>
              </div>
            </ScrollArea>
            <div className="border-t p-4">
              <Button
                size="lg"
                className="h-12 w-full justify-between rounded-xl text-base font-bold"
                onClick={() => {
                  setOpen(false);
                  router.push("/checkout");
                }}
              >
                <span className="flex flex-col items-start text-sm leading-tight">
                  <span>{rupees(subtotal + fee)}</span>
                  <span className="text-xs font-medium opacity-80">TOTAL</span>
                </span>
                <span className="flex items-center gap-1">
                  Proceed <ArrowRight />
                </span>
              </Button>
            </div>
          </>
        )}
      </SheetContent>
    </Sheet>
  );
}

function CartRow({ line, onQty }: { line: CartLine; onQty: (q: number) => void }) {
  return (
    <li className="flex items-center gap-3 p-3">
      <div className="flex size-12 shrink-0 items-center justify-center rounded-lg bg-muted text-2xl">{line.emoji}</div>
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-semibold">{line.name}</p>
        <p className="text-xs text-muted-foreground">{line.unit}</p>
        <p className="text-sm font-bold">{rupees(line.price_paise)}</p>
        {line.available < line.qty && <p className="text-xs font-medium text-fizz">Only {line.available} available</p>}
      </div>
      <div className="flex h-8 items-center rounded-lg bg-primary text-primary-foreground">
        <button type="button" className="flex h-full w-7 items-center justify-center" onClick={() => onQty(line.qty - 1)} aria-label={`Remove one ${line.name}`}>
          <Minus className="size-3.5" />
        </button>
        <span className="min-w-5 text-center text-sm font-bold tabular-nums">{line.qty}</span>
        <button
          type="button"
          className="flex h-full w-7 items-center justify-center disabled:opacity-40"
          onClick={() => onQty(line.qty + 1)}
          disabled={line.qty >= line.available}
          aria-label={`Add one more ${line.name}`}
        >
          <Plus className="size-3.5" />
        </button>
      </div>
    </li>
  );
}

function Row({ label, value, className }: { label: string; value: string; className?: string }) {
  return (
    <div className={`flex justify-between py-0.5 ${className ?? ""}`}>
      <span className="text-muted-foreground">{label}</span>
      <span>{value}</span>
    </div>
  );
}

/** Sticky bar at the bottom of the screen while the cart has items. */
export function CartBar() {
  const { cart, setOpen, open } = useCart();
  const count = cart?.item_count ?? 0;
  if (count === 0 || open) return null;
  return (
    <div className="pointer-events-none fixed inset-x-0 bottom-0 z-30 p-3 md:hidden">
      <button
        type="button"
        onClick={() => setOpen(true)}
        className="pointer-events-auto flex w-full items-center justify-between rounded-2xl bg-primary px-4 py-3 text-primary-foreground shadow-xl"
      >
        <span className="flex items-center gap-3">
          <ShoppingBag className="size-5" />
          <span className="flex flex-col items-start text-sm leading-tight">
            <b>
              {count} item{count === 1 ? "" : "s"}
            </b>
            <span className="opacity-85">{rupees(cart?.subtotal_paise ?? 0)}</span>
          </span>
        </span>
        <span className="flex items-center gap-0.5 font-bold">
          View cart <ChevronRight className="size-4" />
        </span>
      </button>
    </div>
  );
}
