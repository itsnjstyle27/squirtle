"use client";

import { Check, Loader2, LocateFixed, MapPin } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { MapView, type MapMarker } from "@/components/map";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { PRESETS, useLocation } from "@/lib/location";
import { useStores } from "@/lib/queries";
import { cn } from "@/lib/utils";

const BENGALURU: [number, number] = [12.945, 77.625];

export function LocationDialog() {
  const { location, choose, pickerOpen, setPickerOpen } = useLocation();
  const { data: stores } = useStores();
  const [pin, setPin] = useState<{ lat: number; lng: number } | null>(null);
  const [busy, setBusy] = useState<string | null>(null);

  const current = pin ?? (location ? { lat: location.lat, lng: location.lng } : null);

  async function confirm(lat: number, lng: number, label: string) {
    setBusy(label);
    try {
      const loc = await choose(lat, lng, label);
      setPin(null);
      setPickerOpen(false);
      if (loc.service.serviceable) {
        toast.success(`Delivering from ${loc.service.store?.name} in ${loc.service.eta_minutes} mins`);
      } else {
        toast.warning("We don't deliver there yet");
      }
    } catch (e) {
      toast.error(e instanceof Error ? e.message : "Couldn't check that location");
    } finally {
      setBusy(null);
    }
  }

  function useMyLocation() {
    if (!navigator.geolocation) return toast.error("Geolocation isn't available in this browser");
    setBusy("gps");
    navigator.geolocation.getCurrentPosition(
      (p) => {
        setBusy(null);
        setPin({ lat: p.coords.latitude, lng: p.coords.longitude });
      },
      () => {
        setBusy(null);
        toast.error("Couldn't get your location; pick it on the map instead");
      },
      { timeout: 8000 },
    );
  }

  const markers: MapMarker[] = [
    ...(stores ?? []).map((s) => ({ id: s.id, lat: s.lat, lng: s.lng, kind: "emoji" as const, emoji: "🏬", label: `${s.name} store` })),
    ...(current ? [{ id: "pin", lat: current.lat, lng: current.lng, kind: "pin" as const, color: "#ff6a3d", label: "Deliver here" }] : []),
  ];

  return (
    <Dialog open={pickerOpen} onOpenChange={setPickerOpen}>
      <DialogContent className="max-h-[92vh] overflow-y-auto sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle>Where should we deliver?</DialogTitle>
          <DialogDescription>
            Pick a locality or tap the map. We deliver within 3 km of our four Bengaluru stores (dashed circles).
          </DialogDescription>
        </DialogHeader>

        <div className="grid gap-4 md:grid-cols-[1fr_14rem]">
          <div className="relative h-72 overflow-hidden rounded-xl border md:h-96">
            <MapView
              center={current ? [current.lat, current.lng] : BENGALURU}
              zoom={current ? 14 : 12}
              markers={markers}
              circles={(stores ?? []).map((s) => ({ id: s.id, lat: s.lat, lng: s.lng, radius: s.radius_m }))}
              onPick={(lat, lng) => setPin({ lat, lng })}
            />
            {pin && (
              <div className="absolute inset-x-3 bottom-3 z-[500] flex items-center justify-between gap-2 rounded-xl border bg-popover/95 p-2 pl-3 shadow-lg backdrop-blur">
                <span className="truncate text-sm">
                  <MapPin className="mr-1 inline size-4 text-fizz" />
                  {pin.lat.toFixed(4)}, {pin.lng.toFixed(4)}
                </span>
                <Button size="sm" onClick={() => confirm(pin.lat, pin.lng, "Pinned location")} disabled={!!busy}>
                  {busy === "Pinned location" ? <Loader2 className="animate-spin" /> : <Check />}
                  Deliver here
                </Button>
              </div>
            )}
          </div>

          <div className="flex flex-col gap-1.5">
            <Button variant="secondary" onClick={useMyLocation} disabled={!!busy} className="justify-start">
              {busy === "gps" ? <Loader2 className="animate-spin" /> : <LocateFixed />}
              Use my current location
            </Button>
            <p className="mt-2 px-1 text-xs font-semibold text-muted-foreground uppercase">Popular areas</p>
            {PRESETS.map((p) => (
              <button
                key={p.label}
                type="button"
                onClick={() => confirm(p.lat, p.lng, p.label)}
                disabled={!!busy}
                className={cn(
                  "flex items-center gap-2 rounded-lg px-2.5 py-2 text-left text-sm transition-colors hover:bg-muted disabled:opacity-60",
                  location?.label === p.label && "bg-accent text-accent-foreground",
                )}
              >
                {busy === p.label ? <Loader2 className="size-4 shrink-0 animate-spin" /> : <MapPin className="size-4 shrink-0 text-muted-foreground" />}
                <span className="truncate">{p.label}</span>
              </button>
            ))}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
