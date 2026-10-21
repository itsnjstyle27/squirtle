import type { NextConfig } from "next";

// The app renders on the client and talks to the gateway with TanStack
// Query, so Cache Components / Partial Prefetching (server-side caching and
// prerender validation) are left off.
const nextConfig: NextConfig = {
  output: "standalone",
  turbopack: {
    rules: {
      "*.css": {
        loaders: ["@tailwindcss/turbopack"],
        as: "*.css",
      },
    },
  },
};

export default nextConfig;
