# syntax=docker/dockerfile:1.7

# =================================================================== #
# Stage 1 — build                                                     #
# =================================================================== #
FROM golang:1.26-alpine AS builder

# git is needed if any dependency is fetched via VCS; ca-certificates
# is copied into the final image for outbound TLS.
RUN apk add --no-cache git ca-certificates tzdata

WORKDIR /src

# Copy manifests first so dependency download is cached independently
# of source changes — this layer only invalidates when go.mod/go.sum move.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

# Version metadata injected at build time (set by CI from git).
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown

# CGO_ENABLED=0 produces a fully static binary so it can run on
# a distroless/scratch base with no libc present.
# -trimpath strips local filesystem paths from the binary.
# -w -s drop DWARF + symbol table, shrinking the binary notably.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags="-w -s \
        -X main.version=${VERSION} \
        -X main.commit=${COMMIT} \
        -X main.buildDate=${BUILD_DATE}" \
      -o /out/server \
      ./cmd/server

# =================================================================== #
# Stage 2 — runtime                                                   #
# =================================================================== #
# distroless/static: no shell, no package manager, no libc.
# Drastically smaller attack surface than alpine; :nonroot runs as
# uid 65532 by default, so the container never runs as root.
FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app

COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=builder /usr/share/zoneinfo /usr/share/zoneinfo
COPY --from=builder /out/server /app/server

ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_DATE=unknown

LABEL org.opencontainers.image.title="user-management-service" \
      org.opencontainers.image.description="User management microservice (Go, Gin, Postgres, Redis)" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${BUILD_DATE}" \
      org.opencontainers.image.licenses="MIT"

USER nonroot:nonroot

EXPOSE 8080

# No HEALTHCHECK directive here on purpose: distroless has no shell or
# curl to run one. Health is checked externally via GET /healthz —
# by compose (using a separate probe), or by Kubernetes liveness/
# readiness probes, which is where it belongs in production anyway.

ENTRYPOINT ["/app/server"]
