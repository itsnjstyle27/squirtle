"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Loader2 } from "lucide-react";
import { useState, type FormEvent } from "react";
import { toast } from "sonner";
import { MapView } from "@/components/map";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { api, ApiError, newIdempotencyKey } from "@/lib/api";
import { useLocation } from "@/lib/location";
import type { Address, AddressInput } from "@/lib/types";
import { cn } from "@/lib/utils";

const LABELS = ["Home", "Work", "Hotel", "Other"];

type Props = {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  /** Edit this address; null or undefined adds a new one. */
  address?: Address | null;
  onSaved?: (a: Address) => void;
};

export function AddressDialog({ open, onOpenChange, address, onSaved }: Props) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[92vh] overflow-y-auto sm:max-w-lg">
        {/* Remount the form for each address so its fields start fresh. */}
        {open && (
          <AddressForm
            key={address?.id ?? "new"}
            address={address ?? null}
            onDone={(a) => {
              onSaved?.(a);
              onOpenChange(false);
            }}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

function AddressForm({ address, onDone }: { address: Address | null; onDone: (a: Address) => void }) {
  const { location } = useLocation();
  const qc = useQueryClient();
  const start = address ?? (location ? { lat: location.lat, lng: location.lng } : { lat: 12.9716, lng: 77.6412 });
  const [pin, setPin] = useState({ lat: start.lat, lng: start.lng });
  const [form, setForm] = useState<Omit<AddressInput, "lat" | "lng">>({
    label: address?.label ?? "Home",
    house: address?.house ?? "",
    floor: address?.floor ?? "",
    line: address?.line ?? location?.label ?? "",
    landmark: address?.landmark ?? "",
    receiver_name: address?.receiver_name ?? "",
    receiver_phone: address?.receiver_phone ?? "",
  });
  const [forSomeoneElse, setForSomeoneElse] = useState(!!(address?.receiver_name || address?.receiver_phone));
  // One key per form: a double submit or a retry can't create two addresses.
  const [idemKey] = useState(newIdempotencyKey);
  const set = (k: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) => setForm({ ...form, [k]: e.target.value });

  const save = useMutation({
    mutationFn: () => {
      const body: AddressInput = {
        ...form,
        receiver_name: forSomeoneElse ? form.receiver_name : "",
        receiver_phone: forSomeoneElse ? form.receiver_phone : "",
        lat: pin.lat,
        lng: pin.lng,
      };
      return address
        ? api<Address>(`/v1/me/addresses/${address.id}`, {
            method: "PUT",
            json: body,
          })
        : api<Address>("/v1/me/addresses", {
            method: "POST",
            json: body,
            idempotencyKey: idemKey,
          });
    },
    meta: { silent: true },
    onSuccess: (a) => {
      qc.invalidateQueries({ queryKey: ["addresses"] });
      toast.success(address ? "Address updated" : "Address saved");
      onDone(a);
    },
    onError: (err) => {
      const field = err instanceof ApiError ? (err.problem.errors as { field: string; message: string }[] | undefined)?.[0] : undefined;
      toast.error(field ? `${field.field.replaceAll("_", " ")}: ${field.message}` : err.message);
    },
  });

  function submit(e: FormEvent) {
    e.preventDefault();
    save.mutate();
  }

  return (
    <>
      <DialogHeader>
        <DialogTitle>{address ? "Edit address" : "Add delivery address"}</DialogTitle>
        <DialogDescription>Move the pin to your door, then add details so the rider finds you fast.</DialogDescription>
      </DialogHeader>
      <form onSubmit={submit} className="flex flex-col gap-3">
        <div className="h-48 overflow-hidden rounded-xl border">
          <MapView
            center={[pin.lat, pin.lng]}
            zoom={16}
            markers={[
              {
                id: "pin",
                lat: pin.lat,
                lng: pin.lng,
                kind: "pin",
                color: "#ff6a3d",
                label: "Your door",
              },
            ]}
            onPick={(lat, lng) => setPin({ lat, lng })}
          />
        </div>

        <div className="flex flex-wrap gap-2" role="radiogroup" aria-label="Save address as">
          {LABELS.map((l) => (
            <button
              key={l}
              type="button"
              role="radio"
              aria-checked={form.label === l}
              onClick={() => setForm({ ...form, label: l })}
              className={cn("rounded-full border px-3 py-1 text-sm", form.label === l && "border-primary bg-accent font-semibold text-accent-foreground")}
            >
              {l}
            </button>
          ))}
        </div>

        <Field id="addr-house" label="Flat / House no. / Building name" required>
          <Input id="addr-house" required maxLength={120} value={form.house} onChange={set("house")} placeholder="Flat 4B, Lake View Apartments" />
        </Field>
        <Field id="addr-floor" label="Floor (optional)">
          <Input id="addr-floor" maxLength={30} value={form.floor} onChange={set("floor")} placeholder="4" />
        </Field>
        <Field id="addr-line" label="Area / Sector / Locality" required>
          <Input id="addr-line" required maxLength={200} value={form.line} onChange={set("line")} placeholder="12th Main, Indiranagar" />
        </Field>
        <Field id="addr-landmark" label="Nearby landmark (optional)">
          <Input id="addr-landmark" maxLength={120} value={form.landmark} onChange={set("landmark")} placeholder="Opposite the park" />
        </Field>

        <label className="flex items-center gap-2 text-sm font-medium">
          <input type="checkbox" checked={forSomeoneElse} onChange={(e) => setForSomeoneElse(e.target.checked)} className="size-4 accent-[var(--primary)]" />
          Ordering for someone else?
        </label>
        {forSomeoneElse && (
          <div className="grid gap-3 sm:grid-cols-2">
            <Field id="addr-rname" label="Receiver's name">
              <Input id="addr-rname" maxLength={80} value={form.receiver_name} onChange={set("receiver_name")} />
            </Field>
            <Field id="addr-rphone" label="Receiver's phone">
              <Input id="addr-rphone" inputMode="tel" maxLength={16} value={form.receiver_phone} onChange={set("receiver_phone")} placeholder="98450 12345" />
            </Field>
          </div>
        )}

        <DialogFooter>
          <Button type="submit" disabled={save.isPending || !form.house.trim() || !form.line.trim()}>
            {save.isPending && <Loader2 className="animate-spin" />}
            Save address
          </Button>
        </DialogFooter>
      </form>
    </>
  );
}

function Field({ id, label, required, children }: { id: string; label: string; required?: boolean; children: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>
        {label}
        {required && <span className="text-destructive">*</span>}
      </Label>
      {children}
    </div>
  );
}
