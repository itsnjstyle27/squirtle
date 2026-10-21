"use client";

import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from "react";
import { API_URL } from "./api";
import { sessionStore } from "./session";

// Staff live feed over SSE (read with fetch so we can send the bearer token).

export type LiveEvent = { type: string; data: Record<string, unknown> };
type Listener = (e: LiveEvent) => void;

async function readStream(res: Response, onEvent: (e: LiveEvent) => void) {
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
      let type = "message";
      const data: string[] = [];
      for (const line of block.split("\n")) {
        if (line.startsWith("event:")) type = line.slice(6).trim();
        else if (line.startsWith("data:")) data.push(line.slice(5).replace(/^ /, ""));
      }
      if (!data.length) continue;
      try {
        onEvent({ type, data: JSON.parse(data.join("\n")) });
      } catch {
        // ignore malformed frames
      }
    }
  }
}

const LiveContext = createContext<{ subscribe: (l: Listener) => () => void; connected: boolean } | null>(null);

export function LiveProvider({ storeId, enabled, children }: { storeId: string | null; enabled: boolean; children: ReactNode }) {
  const listeners = useRef(new Set<Listener>());
  const [connected, setConnected] = useState(false);

  useEffect(() => {
    if (!enabled) return;
    const ctl = new AbortController();
    let attempt = 0;
    (async () => {
      while (!ctl.signal.aborted) {
        try {
          const token = sessionStore.get()?.token;
          const res = await fetch(`${API_URL}/v1/ops/events/stream${storeId ? `?store_id=${storeId}` : ""}`, {
            headers: { Accept: "text/event-stream", ...(token ? { Authorization: `Bearer ${token}` } : {}) },
            signal: ctl.signal,
            cache: "no-store",
          });
          if (!res.ok || !res.body) throw new Error(String(res.status));
          attempt = 0;
          setConnected(true);
          await readStream(res, (e) => listeners.current.forEach((l) => l(e)));
        } catch {
          // reconnect below
        }
        setConnected(false);
        if (ctl.signal.aborted) return;
        attempt++;
        await new Promise((r) => setTimeout(r, Math.min(15000, 500 * 2 ** attempt)));
      }
    })();
    return () => ctl.abort();
  }, [storeId, enabled]);

  const subscribe = (l: Listener) => {
    listeners.current.add(l);
    return () => {
      listeners.current.delete(l);
    };
  };
  return <LiveContext.Provider value={{ subscribe, connected }}>{children}</LiveContext.Provider>;
}

export function useLive(handler: Listener) {
  const ctx = useContext(LiveContext);
  const ref = useRef(handler);
  useEffect(() => {
    ref.current = handler;
  });
  useEffect(() => ctx?.subscribe((e) => ref.current(e)), [ctx]);
}

export function useLiveConnected() {
  return useContext(LiveContext)?.connected ?? false;
}
