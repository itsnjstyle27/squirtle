# Squirtle customer app

Next.js (App Router) + TypeScript + Tailwind v4 + shadcn/ui (Radix), TanStack
Query, Leaflet with OpenStreetMap tiles. Talks only to the gateway.

```bash
npm install
npm run dev          # http://localhost:3000 (expects the gateway on :8080)
npm run lint
npm run build
```

Notes:

- Pages render on the client. Data comes from the gateway through TanStack
  Query, so Next's Cache Components / Partial Prefetching are switched off in
  `next.config.ts`.
- Session tokens are kept in localStorage for simplicity. A production app
  would use httpOnly cookies behind a backend-for-frontend.
- Catalog owns names and prices; inventory owns stock. The UI joins them
  (`useStockView`), which is the same join the order service does server-side.
