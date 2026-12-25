"use client";

import { useQuery } from "@tanstack/react-query";
import { api, configureAuth } from "./api";
import { createPersistedStore, usePersisted } from "./persisted";
import type { Store, User } from "./types";

export const sessionStore = createPersistedStore<{ token: string; user: User } | null>("squirtle.ops.session", null);
/** The default view: orders from every store, so none is missed. */
export const ALL_STORES = "all";

const storeChoice = createPersistedStore<string | null>("squirtle.ops.store.v2", null);

// An expired token is sent as well: the 401 it gets brings back the login screen.
configureAuth(() => sessionStore.get()?.token ?? null, logout);

async function requestCode(email: string) {
  const r = await api<{ dev_code?: string }>("/v1/auth/otp", { method: "POST", json: { email } });
  return r.dev_code;
}

async function verify(email: string, code: string) {
  const r = await api<{ access_token: string; user: User }>("/v1/auth/verify", { method: "POST", json: { email, code } });
  if (r.user.role !== "staff") throw new Error("This account isn't store staff. Use ops@squirtle.dev.");
  sessionStore.set({ token: r.access_token, user: r.user });
}

function logout() {
  sessionStore.set(null);
}

export function useSession() {
  const session = usePersisted(sessionStore);
  const storeId = usePersisted(storeChoice) ?? ALL_STORES;
  return { user: session?.user ?? null, requestCode, verify, logout, storeId, setStoreId: storeChoice.set };
}

export function useStores() {
  return useQuery({
    queryKey: ["stores"],
    queryFn: () => api<{ stores: Store[] }>("/v1/stores").then((r) => r.stores),
    staleTime: Infinity,
  });
}
