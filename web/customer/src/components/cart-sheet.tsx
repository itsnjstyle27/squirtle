"use client";

import { ArrowRight, ChevronRight, ShoppingBag, Timer, Trash2 } from "lucide-react";
import { useRouter } from "next/navigation";
import { toast } from "sonner";
import { BillCard } from "@/components/bill-card";
import { AddToCart } from "@/components/product-card";
import { Button } from "@/components/ui/button";
import { ScrollArea } from "@/components/ui/scroll-area";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { useCart, type CartLine } from "@/lib/cart";
import { rupees } from "@/lib/format";
import { useLocation } from "@/lib/location";
import { useQuote } from "@/lib/queries";

export function CartSheet() {
  const { cart, open, setOpen, clear } = useCart();
  const { location } = useLocation();
  const router = useRouter();
  const items = cart?.items ?? [];
  const quote = useQuote(open ? items : [], "", 0);
  const bill = quote.data?.bill;

  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetContent className="w-full gap-0 p-0 sm:max-w-md">
        <SheetHeader className="border-b p-4">
          <SheetTitle>My cart</SheetTitle>
          <SheetDescription className="flex items-center gap-1">
            {location?.service.serviceable ? (
              <>
                <Timer className="size-4" /> Delivery in {location.service.eta_minutes} minutes from {location.service.store?.name}
              </>
            ) : (
              "Choose a delivery location to start"
            )}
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
                {bill &&
                  (bill.free_delivery_gap_paise > 0 ? (
                    <div className="rounded-xl bg-fizz-soft px-3 py-2 text-sm">
                      Add <b>{rupees(bill.free_delivery_gap_paise)}</b> more for free delivery
                    </div>
                  ) : (
                    <div className="rounded-xl bg-success-soft px-3 py-2 text-sm">🎉 You unlocked free delivery</div>
                  ))}
                <ul className="flex flex-col divide-y rounded-xl border bg-card">
                  {items.map((l) => (
                    <CartRow key={l.product_id} line={l} />
                  ))}
                </ul>
                <BillCard bill={bill} />
                <button type="button" onClick={() => clear().catch((e: Error) => toast.error(e.message))} className="flex items-center gap-1 self-start text-xs text-muted-foreground hover:text-destructive">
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
                  <span>{bill ? rupees(bill.total_paise) : rupees(cart?.subtotal_paise ?? 0)}</span>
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

function CartRow({ line }: { line: CartLine }) {
  return (
    <li className="flex items-center gap-3 p-3">
      <div className="flex size-12 shrink-0 items-center justify-center rounded-lg bg-muted text-2xl">{line.emoji}</div>
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-semibold">{line.name}</p>
        <p className="text-xs text-muted-foreground">{line.unit}</p>
        <p className="text-sm font-bold">
          {rupees(line.price_paise)}
          {line.mrp_paise > line.price_paise && <span className="ml-1.5 text-xs font-normal text-muted-foreground line-through">{rupees(line.mrp_paise)}</span>}
        </p>
        {line.available < line.qty && <p className="text-xs font-medium text-fizz">Only {line.available} available</p>}
      </div>
      <AddToCart product={{ ...line, id: line.product_id }} available={line.available} />
    </li>
  );
}

/** Floating "View cart" bar while the cart has items. */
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
