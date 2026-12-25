"use client";

import { createContext, useContext, useMemo, useState, type ReactNode } from "react";
import { api } from "./api";
import { createPersistedStore, useIsClient, usePersisted } from "./persisted";
import type { Serviceability } from "./types";

type DeliveryLocation = {
  lat: number;
  lng: number;
  label: string;
  service: Serviceability;
};

/** Preset localities. Two are deliberately outside every store's radius. */
export const PRESETS: { label: string; lat: number; lng: number }[] = [
  { label: "Indiranagar, 100 Feet Road", lat: 12.9784, lng: 77.6408 },
  { label: "Koramangala 5th Block", lat: 12.9345, lng: 77.619 },
  { label: "HSR Layout, Sector 2", lat: 12.9105, lng: 77.646 },
  { label: "Jayanagar 4th Block", lat: 12.9293, lng: 77.5824 },
  { label: "Domlur", lat: 12.961, lng: 77.6387 },
  { label: "BTM Layout", lat: 12.9166, lng: 77.6101 },
  { label: "MG Road", lat: 12.9756, lng: 77.605 },
  { label: "Whitefield", lat: 12.9698, lng: 77.75 },
];

const locationStore = createPersistedStore<DeliveryLocation | null>("squirtle.location", null);

async function choose(lat: number, lng: number, label: string): Promise<DeliveryLocation> {
  const service = await api<Serviceability>(`/v1/serviceability?lat=${lat}&lng=${lng}`);
  const loc = { lat, lng, label, service };
  locationStore.set(loc);
  return loc;
}

type LocationContextValue = {
  location: DeliveryLocation | null;
  storeId: string | null;
  /** Checks serviceability for the point and saves it. */
  choose: (lat: number, lng: number, label: string) => Promise<DeliveryLocation>;
  pickerOpen: boolean;
  setPickerOpen: (open: boolean) => void;
};

const LocationContext = createContext<LocationContextValue | null>(null);

export function LocationProvider({ children }: { children: ReactNode }) {
  const location = usePersisted(locationStore);
  const isClient = useIsClient();
  const [userOpen, setUserOpen] = useState<boolean | null>(null);

  // First visit: open the picker until a location is chosen.
  const pickerOpen = userOpen ?? (isClient && !location);

  const storeId = location?.service.serviceable ? (location.service.store?.id ?? null) : null;
  const value = useMemo(
    () => ({ location, storeId, choose, pickerOpen, setPickerOpen: setUserOpen }),
    [location, storeId, pickerOpen],
  );
  return <LocationContext.Provider value={value}>{children}</LocationContext.Provider>;
}

export function useLocation(): LocationContextValue {
  const ctx = useContext(LocationContext);
  if (!ctx) throw new Error("useLocation outside LocationProvider");
  return ctx;
}
