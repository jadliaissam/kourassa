# Kourassa API image. Build context: backend/.
#   docker build --build-arg REVISION=<git sha> -t kourassa-api backend
FROM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
# Dependency layer first, cached until go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# Last, so a new sha only invalidates the final build step.
ARG REVISION=dev
RUN go build \
      -ldflags "-s -w -X github.com/jadliaissam/kourassa/backend/internal/config.BuildRevision=${REVISION}" \
      -o /out/kourassa ./cmd/kourassa

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/kourassa /kourassa
ARG REVISION=dev
LABEL org.opencontainers.image.source="https://github.com/jadliaissam/kourassa" \
      org.opencontainers.image.revision="${REVISION}"
EXPOSE 8080
USER nonroot:nonroot
# Liveness only: GET localhost:$PORT/livez, no database check (swarm replaces
# unhealthy containers, which would not fix a database outage). /healthz
# reports the database for smoke tests and the uptime monitor. The listener
# opens after startup, so the start period covers the database wait (60 s),
# the migration advisory-lock wait (5 min) and the migrations themselves.
HEALTHCHECK --interval=15s --timeout=5s --start-period=7m --retries=3 \
  CMD ["/kourassa", "-healthcheck"]
ENTRYPOINT ["/kourassa"]
