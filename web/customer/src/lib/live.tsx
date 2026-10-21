"use client";

import { useQueryClient } from "@tanstack/react-query";
import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { API_URL } from "./api";
import { useAuth } from "./auth";
import { createPersistedStore } from "./persisted";

// Live updates over Server-Sent Events from the notification service. We
// read the stream with fetch() instead of EventSource because EventSource
// cannot send an Authorization header (and tokens don't belong in URLs).

export type LiveEvent = { id?: string; type: string; data: Record<string, unknown> };
type Listener = (e: LiveEvent) => void;

const sessionStore = createPersistedStore<{ token: string } | null>("squirtle.session", null);

/** Parses an SSE byte stream, calling onEvent per message. Resolves when the stream ends. */
async function readStream(res: Response, onEvent: (e: LiveEvent) => void, onId: (id: string) => void) {
  const reader = res.body!.pipeThrough(new TextDecoderStream()).getReader();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) return;
    buf += value;
    let sep: number;
    while ((sep = buf.indexOf("\n\n")) >= 0) {
      const block = buf.slice(0, sep);
      buf = buf.slice(sep + 2);
      let id: string | undefined;
      let type = "message";
      const data: string[] = [];
      for (const line of block.split("\n")) {
        if (line.startsWith(":")) continue; // heartbeat comment
        const i = line.indexOf(":");
        const field = i < 0 ? line : line.slice(0, i);
        const val = i < 0 ? "" : line.slice(i + 1).replace(/^ /, "");
        if (field === "id") id = val;
        else if (field === "event") type = val;
        else if (field === "data") data.push(val);
      }
      if (id) onId(id);
      if (!data.length) continue;
      try {
        onEvent({ id, type, data: JSON.parse(data.join("\n")) });
      } catch {
        // ignore malformed frames
      }
    }
  }
}

const LiveContext = createContext<{ subscribe: (l: Listener) => () => void; connected: boolean } | null>(null);

export function LiveProvider({ path, children }: { path: string; children: ReactNode }) {
  const { user } = useAuth();
  const listeners = useRef(new Set<Listener>());
  const [connected, setConnected] = useState(false);

  useEffect(() => {
    if (!user) return;
    const ctl = new AbortController();
    let lastId: string | null = null;
    let attempt = 0;

    (async () => {
      while (!ctl.signal.aborted) {
        const token = sessionStore.get()?.token;
        try {
          const headers: Record<string, string> = { Accept: "text/event-stream" };
          if (token) headers.Authorization = `Bearer ${token}`;
          if (lastId) headers["Last-Event-ID"] = lastId;
          const res = await fetch(API_URL + path, { headers, signal: ctl.signal, cache: "no-store" });
          if (!res.ok || !res.body) throw new Error(`stream ${res.status}`);
          attempt = 0;
          setConnected(true);
          await readStream(
            res,
            (e) => listeners.current.forEach((l) => l(e)),
            (id) => (lastId = id),
          );
        } catch {
          // fall through to reconnect
        }
        setConnected(false);
        if (ctl.signal.aborted) return;
        attempt++;
        const wait = Math.min(15000, 500 * 2 ** attempt) * (0.5 + Math.random() / 2);
        await new Promise((r) => setTimeout(r, wait));
      }
    })();
    return () => ctl.abort();
  }, [user, path]);

  const subscribe = (l: Listener) => {
    listeners.current.add(l);
    return () => {
      listeners.current.delete(l);
    };
  };
  return <LiveContext.Provider value={{ subscribe, connected }}>{children}</LiveContext.Provider>;
}

export function useLiveEvents(handler: Listener) {
  const ctx = useContext(LiveContext);
  const ref = useRef(handler);
  useEffect(() => {
    ref.current = handler;
  });
  useEffect(() => ctx?.subscribe((e) => ref.current(e)), [ctx]);
}

export function useLiveConnected(): boolean {
  return useContext(LiveContext)?.connected ?? false;
}

export type RiderPosition = { lat: number; lng: number; progress: number; eta_seconds: number };

/** Keeps one order fresh: refetches on any event about it, tracks the rider. */
export function useOrderStream(orderId: string, enabled: boolean): RiderPosition | null {
  const qc = useQueryClient();
  const [rider, setRider] = useState<RiderPosition | null>(null);
  useLiveEvents((e) => {
    if (!enabled || e.data.order_id !== orderId) return;
    if (e.type === "RiderLocationUpdated") {
      setRider({
        lat: Number(e.data.lat),
        lng: Number(e.data.lng),
        progress: Number(e.data.progress),
        eta_seconds: Number(e.data.eta_seconds),
      });
      return;
    }
    qc.invalidateQueries({ queryKey: ["order", orderId] });
    qc.invalidateQueries({ queryKey: ["orders"] });
  });
  return rider;
}
