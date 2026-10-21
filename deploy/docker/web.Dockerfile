# syntax=docker/dockerfile:1.7
# One recipe for both Next.js apps:
#   docker build --build-arg APP=customer -f deploy/docker/web.Dockerfile .
# NEXT_PUBLIC_* values are inlined at build time (they run in the browser).

FROM node:22-alpine AS deps
ARG APP
WORKDIR /app
COPY web/${APP}/package.json web/${APP}/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --no-audit --no-fund

FROM node:22-alpine AS build
ARG APP
ARG NEXT_PUBLIC_API_URL=http://localhost:8080
ARG NEXT_PUBLIC_JAEGER_URL=http://localhost:16686
WORKDIR /app
ENV NEXT_TELEMETRY_DISABLED=1 \
    NEXT_PUBLIC_API_URL=${NEXT_PUBLIC_API_URL} \
    NEXT_PUBLIC_JAEGER_URL=${NEXT_PUBLIC_JAEGER_URL}
COPY --from=deps /app/node_modules ./node_modules
COPY web/${APP}/ ./
RUN npm run build

# Standalone output: just the server and the files it traced, no node_modules.
FROM node:22-alpine
WORKDIR /app
ENV NODE_ENV=production NEXT_TELEMETRY_DISABLED=1 PORT=3000 HOSTNAME=0.0.0.0
COPY --from=build /app/.next/standalone ./
COPY --from=build /app/.next/static ./.next/static
COPY --from=build /app/public ./public
USER node
EXPOSE 3000
HEALTHCHECK --interval=5s --timeout=3s --start-period=10s --retries=20 CMD wget -qO- http://127.0.0.1:3000/ >/dev/null || exit 1
CMD ["node", "server.js"]
