"use client";

import type { ReactNode } from "react";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { rupees } from "@/lib/format";
import type { Address, Bill } from "@/lib/types";

export function formatAddress(a: Pick<Address, "house" | "floor" | "line" | "landmark">): string {
  return [a.house, a.floor && `Floor ${a.floor}`, a.line, a.landmark && `Near ${a.landmark}`].filter(Boolean).join(", ");
}

export function BillCard({ bill, loading, fees }: { bill?: Bill; loading?: boolean; fees?: { delivery_fee_paise: number } }) {
  if (loading || !bill) return <Skeleton className="h-64 rounded-2xl" />;
  return (
    <section className="rounded-2xl border bg-card p-4 text-sm" aria-labelledby="bill-heading">
      <h2 id="bill-heading" className="mb-3 font-extrabold">
        Bill details
      </h2>
      <BillLine
        label="Items total"
        value={
          <>
            {bill.mrp_total_paise > bill.item_total_paise && <span className="mr-1.5 text-muted-foreground line-through">{rupees(bill.mrp_total_paise)}</span>}
            {rupees(bill.item_total_paise)}
          </>
        }
        badge={bill.mrp_total_paise > bill.item_total_paise ? `Saved ${rupees(bill.mrp_total_paise - bill.item_total_paise)}` : undefined}
      />
      <BillLine
        label="Delivery charge"
        hint="Free on orders of ₹199 or more"
        value={
          bill.delivery_fee_paise === 0 ? (
            <>
              <span className="mr-1.5 text-muted-foreground line-through">{rupees(fees?.delivery_fee_paise ?? 2500)}</span>
              <span className="font-semibold text-success">FREE</span>
            </>
          ) : (
            rupees(bill.delivery_fee_paise)
          )
        }
      />
      <BillLine label="Handling charge" hint="Covers packing material and store operations" value={rupees(bill.handling_fee_paise)} />
      {bill.small_cart_fee_paise > 0 && <BillLine label="Small cart charge" hint="Applies to orders below ₹99" value={rupees(bill.small_cart_fee_paise)} />}
      {bill.late_night_fee_paise > 0 && <BillLine label="Late night fee" hint="Applies between 11 pm and 6 am" value={rupees(bill.late_night_fee_paise)} />}
      {bill.coupon_discount_paise > 0 && (
        <BillLine label={`Coupon (${bill.coupon_code})`} value={<span className="text-success">-{rupees(bill.coupon_discount_paise)}</span>} />
      )}
      {bill.tip_paise > 0 && <BillLine label="Tip for your rider" value={rupees(bill.tip_paise)} />}
      <Separator className="my-2" />
      <div className="flex justify-between text-base font-extrabold">
        <span>Grand total</span>
        <span>{rupees(bill.total_paise)}</span>
      </div>
      {bill.savings_paise > 0 && (
        <p className="mt-3 rounded-lg bg-success-soft px-3 py-2 text-center text-sm font-semibold text-success">
          Your total savings: {rupees(bill.savings_paise)}
        </p>
      )}
    </section>
  );
}

function BillLine({ label, value, hint, badge }: { label: string; value: ReactNode; hint?: string; badge?: string }) {
  return (
    <div className="flex items-start justify-between gap-3 py-1">
      <span className="text-muted-foreground">
        <span className="flex items-center gap-1">
          {label}
          {badge && <span className="rounded bg-success-soft px-1.5 py-0.5 text-[10px] font-bold text-success">{badge}</span>}
        </span>
        {hint && <span className="block text-[11px] opacity-80">{hint}</span>}
      </span>
      <span className="shrink-0">{value}</span>
    </div>
  );
}
