"use client";

import { createPersistedStore, usePersisted } from "./persisted";

const store = createPersistedStore<string[]>("squirtle.recent-searches", []);
const MAX = 8;

/** The customer's last few searches, newest first (kept in this browser). */
export function useRecentSearches() {
  const recent = usePersisted(store);
  return {
    recent,
    remember: (term: string) => {
      const t = term.trim().toLowerCase();
      if (t.length < 2) return;
      store.set([t, ...store.get().filter((x) => x !== t)].slice(0, MAX));
    },
    clear: () => store.set([]),
  };
}
