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
import { api, newIdempotencyKey } from "@/lib/api";
import { useLocation } from "@/lib/location";
import type { Address } from "@/lib/types";
import { cn } from "@/lib/utils";

const LABELS = ["Home", "Work", "Other"];

export function AddressDialog({ open, onOpenChange, onCreated }: { open: boolean; onOpenChange: (o: boolean) => void; onCreated: (a: Address) => void }) {
  const { location } = useLocation();
  const qc = useQueryClient();
  const [pin, setPin] = useState<{ lat: number; lng: number } | null>(null);
  const [label, setLabel] = useState("Home");
  const [line, setLine] = useState("");
  // One key per dialog session: a double submit or a retry can't create two addresses.
  const [idemKey, setIdemKey] = useState(newIdempotencyKey);

  const point = pin ?? (location ? { lat: location.lat, lng: location.lng } : { lat: 12.9716, lng: 77.6412 });

  const create = useMutation({
    mutationFn: () =>
      api<Address>("/v1/me/addresses", { method: "POST", json: { label, line, lat: point.lat, lng: point.lng }, idempotencyKey: idemKey }),
    onSuccess: (a) => {
      qc.invalidateQueries({ queryKey: ["addresses"] });
      toast.success("Address saved");
      onCreated(a);
      onOpenChange(false);
      setLine("");
      setPin(null);
      setIdemKey(newIdempotencyKey());
    },
  });

  function submit(e: FormEvent) {
    e.preventDefault();
    create.mutate();
  }

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>Add delivery address</DialogTitle>
          <DialogDescription>Drop the pin on your door, then add details for the rider.</DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="flex flex-col gap-3">
          <div className="h-56 overflow-hidden rounded-xl border">
            <MapView
              center={[point.lat, point.lng]}
              zoom={16}
              markers={[{ id: "pin", lat: point.lat, lng: point.lng, kind: "pin", color: "#ff6a3d", label: "Your door" }]}
              onPick={(lat, lng) => setPin({ lat, lng })}
            />
          </div>
          <div className="flex gap-2" role="radiogroup" aria-label="Address label">
            {LABELS.map((l) => (
              <button
                key={l}
                type="button"
                role="radio"
                aria-checked={label === l}
                onClick={() => setLabel(l)}
                className={cn("rounded-full border px-3 py-1 text-sm", label === l && "border-primary bg-accent font-semibold text-accent-foreground")}
              >
                {l}
              </button>
            ))}
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="addr-line">Flat, building, street</Label>
            <Input id="addr-line" required maxLength={200} value={line} onChange={(e) => setLine(e.target.value)} placeholder="Flat 4B, Lake View Apartments, 12th Main" />
          </div>
          <DialogFooter>
            <Button type="submit" disabled={create.isPending || !line.trim()}>
              {create.isPending && <Loader2 className="animate-spin" />}
              Save address
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
