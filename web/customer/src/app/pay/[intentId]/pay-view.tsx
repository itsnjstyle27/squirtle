"use client";

import { useMutation, useQuery } from "@tanstack/react-query";
import { Building2, CheckCircle2, Clock, CreditCard, Loader2, Lock, Smartphone, XCircle } from "lucide-react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { LogoMark } from "@/components/brand/logo";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useIdempotencyKey } from "@/hooks/use-idempotency-key";
import { api } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { rupees, shortId } from "@/lib/format";
import { useIsClient } from "@/lib/persisted";
import type { PaymentIntent } from "@/lib/types";
import { cn } from "@/lib/utils";

type Outcome = "success" | "fail" | "timeout";
type Method = "upi" | "card" | "netbanking";

const methods: { id: Method; label: string; icon: typeof Smartphone; hint: string }[] = [
  { id: "upi", label: "UPI", icon: Smartphone, hint: "Pay with any UPI app on your phone" },
  { id: "card", label: "Credit or debit card", icon: CreditCard, hint: "Visa, Mastercard, RuPay" },
  { id: "netbanking", label: "Net banking", icon: Building2, hint: "All major Indian banks" },
];

const outcomes: { outcome: Outcome; label: string; hint: string; icon: typeof CheckCircle2; className: string }[] = [
  { outcome: "success", label: "Pay successfully", hint: "The provider confirms by webhook (sent twice, to test idempotency)", icon: CheckCircle2, className: "bg-success text-white hover:bg-success/90" },
  { outcome: "fail", label: "Decline payment", hint: "Declined: the saga releases your items", icon: XCircle, className: "bg-destructive text-white hover:bg-destructive/90" },
  { outcome: "timeout", label: "Never respond", hint: "No webhook arrives: the order times out and compensates", icon: Clock, className: "bg-secondary text-secondary-foreground hover:bg-secondary/80" },
];

/** A sandbox stand-in for a real payment provider's hosted checkout page. */
export function PayView({ intentId }: { intentId: string }) {
  const isClient = useIsClient();
  const { user, openLogin } = useAuth();
  const router = useRouter();
  const [method, setMethod] = useState<Method>("upi");
  const [idemKey, renewIdemKey] = useIdempotencyKey();
  const intent = useQuery({
    queryKey: ["intent", intentId],
    queryFn: () => api<PaymentIntent>(`/v1/payments/${intentId}`),
    enabled: !!user,
  });
  const simulate = useMutation({
    mutationFn: (outcome: Outcome) =>
      api<{ intent: PaymentIntent }>(`/v1/payments/${intentId}/simulate`, { method: "POST", json: { outcome }, idempotencyKey: idemKey }),
    onSuccess: (res) => router.push(`/orders/${res.intent.order_id}`),
    onError: renewIdemKey,
  });

  if (!isClient) return <Skeleton className="mx-auto h-96 max-w-md rounded-3xl" />;
  if (!user) {
    return (
      <div className="flex flex-col items-center gap-3 py-20">
        <Button onClick={() => openLogin()}>Sign in to pay</Button>
      </div>
    );
  }
  const payable = intent.data?.status === "REQUIRES_PAYMENT";

  return (
    <div className="mx-auto flex max-w-md flex-col gap-4 py-4">
      <div className="overflow-hidden rounded-3xl border bg-card shadow-lg">
        <div className="flex items-center justify-between bg-[linear-gradient(135deg,#1f2a44,#3c4a7a)] px-5 py-4 text-white">
          <span className="flex items-center gap-2 font-bold">
            <LogoMark className="size-7" /> Squirtle Pay
          </span>
          <span className="rounded-full bg-white/15 px-2.5 py-0.5 text-xs font-semibold tracking-wide uppercase">Sandbox</span>
        </div>
        <div className="p-5">
          {intent.isLoading || !intent.data ? (
            <Skeleton className="h-24" />
          ) : (
            <>
              <p className="text-sm text-muted-foreground">Amount due for order #{shortId(intent.data.order_id)}</p>
              <p className="mt-1 text-4xl font-extrabold tabular-nums">{rupees(intent.data.amount_paise)}</p>
              {!payable && (
                <p className="mt-3 rounded-lg bg-muted px-3 py-2 text-sm">
                  This payment is <b>{intent.data.status.toLowerCase()}</b>.{" "}
                  <button type="button" className="font-semibold text-primary underline" onClick={() => router.push(`/orders/${intent.data!.order_id}`)}>
                    Back to your order
                  </button>
                </p>
              )}
            </>
          )}

          <h2 className="mt-5 mb-2 text-sm font-bold">Choose a payment method</h2>
          <div className="flex flex-col gap-2" role="radiogroup" aria-label="Payment method">
            {methods.map((m) => (
              <button
                key={m.id}
                type="button"
                role="radio"
                aria-checked={method === m.id}
                onClick={() => setMethod(m.id)}
                className={cn("flex items-center gap-3 rounded-xl border p-3 text-left hover:bg-muted", method === m.id && "border-primary bg-accent/60")}
              >
                <m.icon className="size-5 text-primary" />
                <span>
                  <b className="block text-sm">{m.label}</b>
                  <span className="text-xs text-muted-foreground">{m.hint}</span>
                </span>
              </button>
            ))}
          </div>

          <div className="mt-5 rounded-2xl border border-dashed p-3">
            <p className="mb-2 text-xs font-bold tracking-wide text-muted-foreground uppercase">Sandbox: pick what the provider does</p>
            <div className="flex flex-col gap-2.5">
              {outcomes.map((o) => (
                <div key={o.outcome}>
                  <Button
                    size="lg"
                    className={`h-12 w-full rounded-xl text-base font-bold ${o.className}`}
                    disabled={simulate.isPending || !payable}
                    onClick={() => simulate.mutate(o.outcome)}
                  >
                    {simulate.isPending && simulate.variables === o.outcome ? <Loader2 className="animate-spin" /> : <o.icon />}
                    {o.label}
                  </Button>
                  <p className="mt-1 px-1 text-xs text-muted-foreground">{o.hint}</p>
                </div>
              ))}
            </div>
          </div>
        </div>
      </div>
      <p className="flex items-center justify-center gap-1.5 text-xs text-muted-foreground">
        <Lock className="size-3.5" /> No card, UPI or bank details are collected. Nothing is charged.
      </p>
    </div>
  );
}
