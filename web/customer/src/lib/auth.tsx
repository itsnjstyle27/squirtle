"use client";

import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { api, configureAuth } from "./api";
import { createPersistedStore, usePersisted } from "./persisted";
import type { User } from "./types";

// Tokens live in localStorage: simple for a learning project. A production
// app would keep them in httpOnly cookies behind a BFF to limit XSS damage.

type Session = { token: string; user: User; expiresAt: number } | null;

const sessionStore = createPersistedStore<Session>("squirtle.session", null);

function currentToken(): string | null {
  const s = sessionStore.get();
  if (!s || s.expiresAt < Date.now()) return null;
  return s.token;
}

configureAuth(currentToken, () => sessionStore.set(null));

type AuthContextValue = {
  user: User | null;
  requestCode: (email: string) => Promise<{ devCode?: string }>;
  verify: (email: string, code: string) => Promise<User>;
  logout: () => void;
  /** Replaces the signed-in user's profile (after PATCH /v1/me). */
  updateUser: (user: User) => void;
  loginOpen: boolean;
  openLogin: (onSuccess?: () => void) => void;
  closeLogin: (success?: boolean) => void;
};

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const session = usePersisted(sessionStore);
  const [loginOpen, setLoginOpen] = useState(false);
  const [afterLogin, setAfterLogin] = useState<(() => void) | null>(null);
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 60_000);
    return () => clearInterval(t);
  }, []);

  const user = session && session.expiresAt > now ? session.user : null;

  const requestCode = useCallback(async (email: string) => {
    const res = await api<{ sent: boolean; dev_code?: string }>("/v1/auth/otp", { method: "POST", json: { email } });
    return { devCode: res.dev_code };
  }, []);

  const verify = useCallback(async (email: string, code: string) => {
    const res = await api<{ access_token: string; expires_in: number; user: User }>("/v1/auth/verify", {
      method: "POST",
      json: { email, code },
    });
    sessionStore.set({ token: res.access_token, user: res.user, expiresAt: Date.now() + res.expires_in * 1000 });
    return res.user;
  }, []);

  const logout = useCallback(() => sessionStore.set(null), []);

  const updateUser = useCallback((next: User) => {
    const s = sessionStore.get();
    if (s) sessionStore.set({ ...s, user: next });
  }, []);

  const openLogin = useCallback((onSuccess?: () => void) => {
    setAfterLogin(() => onSuccess ?? null);
    setLoginOpen(true);
  }, []);

  const closeLogin = useCallback(
    (success?: boolean) => {
      setLoginOpen(false);
      if (success && afterLogin) afterLogin();
      setAfterLogin(null);
    },
    [afterLogin],
  );

  const value = useMemo(
    () => ({ user, requestCode, verify, logout, updateUser, loginOpen, openLogin, closeLogin }),
    [user, requestCode, verify, logout, updateUser, loginOpen, openLogin, closeLogin],
  );
  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth outside AuthProvider");
  return ctx;
}
