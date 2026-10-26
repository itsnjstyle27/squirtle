"use client";

import { createContext, useCallback, useContext, useMemo, type ReactNode } from "react";
import { api, configureAuth } from "./api";
import { createPersistedStore, usePersisted } from "./persisted";
import type { Store, User } from "./types";

type Session = { token: string; user: User; expiresAt: number } | null;

export const sessionStore = createPersistedStore<Session>("squirtle.ops.session", null);
/** The default view: orders from every store, so none is missed. */
export const ALL_STORES = "all";

const storeChoice = createPersistedStore<string | null>("squirtle.ops.store.v2", null);

configureAuth(
  () => {
    const s = sessionStore.get();
    return s && s.expiresAt > Date.now() ? s.token : null;
  },
  () => sessionStore.set(null),
);

type Ctx = {
  user: User | null;
  requestCode: (email: string) => Promise<string | undefined>;
  verify: (email: string, code: string) => Promise<User>;
  logout: () => void;
  storeId: string;
  setStoreId: (id: string) => void;
};

const SessionContext = createContext<Ctx | null>(null);

export class NotStaffError extends Error {}

export function SessionProvider({ children }: { children: ReactNode }) {
  const session = usePersisted(sessionStore);
  const storeId = usePersisted(storeChoice) ?? ALL_STORES;

  const requestCode = useCallback(async (email: string) => {
    const r = await api<{ dev_code?: string }>("/v1/auth/otp", { method: "POST", json: { email } });
    return r.dev_code;
  }, []);

  const verify = useCallback(async (email: string, code: string) => {
    const r = await api<{ access_token: string; expires_in: number; user: User }>("/v1/auth/verify", { method: "POST", json: { email, code } });
    if (r.user.role !== "staff") throw new NotStaffError("This account isn't store staff. Use ops@squirtle.dev.");
    sessionStore.set({ token: r.access_token, user: r.user, expiresAt: Date.now() + r.expires_in * 1000 });
    return r.user;
  }, []);

  const value = useMemo<Ctx>(
    () => ({
      user: session?.user ?? null,
      requestCode,
      verify,
      logout: () => sessionStore.set(null),
      storeId,
      setStoreId: (id) => storeChoice.set(id),
    }),
    [session, requestCode, verify, storeId],
  );
  return <SessionContext.Provider value={value}>{children}</SessionContext.Provider>;
}

export function useSession(): Ctx {
  const ctx = useContext(SessionContext);
  if (!ctx) throw new Error("useSession outside SessionProvider");
  return ctx;
}

export function useStoresQueryFn() {
  return () => api<{ stores: Store[] }>("/v1/stores").then((r) => r.stores);
}
