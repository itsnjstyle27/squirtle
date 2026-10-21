"use client";

import { MapPin } from "lucide-react";
import { Button } from "@/components/ui/button";
import { useLocation } from "@/lib/location";
import { useStores } from "@/lib/queries";

export function NotServiceable() {
  const { location, setPickerOpen } = useLocation();
  const { data: stores } = useStores();
  return (
    <section className="mx-auto flex max-w-xl flex-col items-center gap-4 rounded-3xl border bg-card px-6 py-12 text-center">
      <div className="text-6xl" aria-hidden="true">
        🛵💨
      </div>
      <h1 className="text-2xl font-extrabold">We&apos;re not in {location?.label ?? "your area"} yet</h1>
      <p className="text-muted-foreground">
        Squirtle delivers within 3 km of our dark stores. Try an address near one of them.
      </p>
      <div className="flex flex-wrap justify-center gap-2">
        {(stores ?? []).map((s) => (
          <span key={s.id} className="inline-flex items-center gap-1 rounded-full bg-muted px-3 py-1 text-sm">
            <MapPin className="size-3.5 text-fizz" /> {s.name}
          </span>
        ))}
      </div>
      <Button size="lg" onClick={() => setPickerOpen(true)}>
        Change location
      </Button>
    </section>
  );
}
