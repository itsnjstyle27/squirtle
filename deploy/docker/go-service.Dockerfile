# syntax=docker/dockerfile:1.7
# One recipe for every Go service: docker build --build-arg SERVICE=order -f deploy/docker/go-service.Dockerfile .
# Each service builds as its own module (GOWORK=off) with only the shared
# modules it depends on copied in.

FROM golang:1.27.3-alpine AS build
ARG SERVICE
WORKDIR /src
ENV GOWORK=off CGO_ENABLED=0 GOFLAGS=-trimpath

# Dependencies first, so code changes don't invalidate the module cache layer.
COPY pkg/go.mod pkg/go.sum pkg/
COPY contracts/gen/go/go.mod contracts/gen/go/go.sum contracts/gen/go/
COPY services/${SERVICE}/go.mod services/${SERVICE}/go.sum services/${SERVICE}/
RUN --mount=type=cache,target=/go/pkg/mod \
    cd services/${SERVICE} && go mod download

COPY pkg pkg
COPY contracts/gen/go contracts/gen/go
COPY services/${SERVICE} services/${SERVICE}
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    cd services/${SERVICE} && go build -ldflags="-s -w" -o /out/service ./cmd/${SERVICE}

# distroless: no shell, no package manager, runs as non-root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/service /service
USER nonroot:nonroot
EXPOSE 8080 9090
HEALTHCHECK --interval=5s --timeout=3s --start-period=10s --retries=20 CMD ["/service", "healthcheck"]
ENTRYPOINT ["/service"]
