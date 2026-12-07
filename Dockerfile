# syntax=docker/dockerfile:1
# Multi-stage build for all services. Targets:
#   docker build --target platform -t surfspot-platform .
#   docker build --target simulated-client -t surfspot-simulated-client .
#   docker build --target policy-engine -t surfspot-policy-engine .

# --- UI build -----------------------------------------------------------------
FROM node:26.14.0-alpine AS ui
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# --- Go build (static, pure Go: no cgo needed for SQLite) ---------------------
FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/web/dist/browser ./web/dist/browser
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/platform ./cmd/platform && \
    go build -trimpath -ldflags="-s -w" -o /out/simulated-client ./cmd/simulated-client && \
    go build -trimpath -ldflags="-s -w" -o /out/policy-engine ./cmd/policy-engine && \
    go build -trimpath -ldflags="-s -w" -o /out/healthcheck ./cmd/healthcheck && \
    mkdir -p /out/data

# --- Runtime images: distroless, non-root ------------------------------------
FROM gcr.io/distroless/static-debian12:nonroot AS runtime-base
COPY --from=build /out/healthcheck /usr/local/bin/healthcheck
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532

FROM runtime-base AS platform
COPY --from=build /out/platform /usr/local/bin/platform
ENV PLATFORM_ADDR=:8080 PLATFORM_DB=/data/platform.db
EXPOSE 8080
VOLUME /data
HEALTHCHECK --interval=10s --timeout=3s --retries=3 CMD ["healthcheck", "http://127.0.0.1:8080/api/health"]
ENTRYPOINT ["platform"]

FROM runtime-base AS simulated-client
COPY --from=build /out/simulated-client /usr/local/bin/simulated-client
ENV CLIENT_ADDR=:8081 CLIENT_DB=/data/client.db
EXPOSE 8081
VOLUME /data
HEALTHCHECK --interval=10s --timeout=3s --retries=3 CMD ["healthcheck", "http://127.0.0.1:8081/metrics"]
ENTRYPOINT ["simulated-client"]

FROM runtime-base AS policy-engine
COPY --from=build /out/policy-engine /usr/local/bin/policy-engine
ENV POLICY_ENGINE_ADDR=:8082
EXPOSE 8082
HEALTHCHECK --interval=10s --timeout=3s --retries=3 CMD ["healthcheck", "http://127.0.0.1:8082/healthz"]
ENTRYPOINT ["policy-engine"]
