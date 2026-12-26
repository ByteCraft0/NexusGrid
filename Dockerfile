# syntax=docker/dockerfile:1

ARG GO_VERSION=1.27
ARG NODE_VERSION=22-alpine
ARG ALPINE_VERSION=3.21

FROM golang:${GO_VERSION}-alpine AS go-builder
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY api/ api/
COPY cmd/ cmd/
COPY internal/ internal/

ARG VERSION=0.0.0-dev
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X github.com/ByteCraft0/NexusGrid/internal/buildinfo.Version=${VERSION}" -o /out/controller ./cmd/controller && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X github.com/ByteCraft0/NexusGrid/internal/buildinfo.Version=${VERSION}" -o /out/worker ./cmd/worker && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X github.com/ByteCraft0/NexusGrid/internal/buildinfo.Version=${VERSION}" -o /out/migrate ./cmd/migrate && \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w -X github.com/ByteCraft0/NexusGrid/internal/buildinfo.Version=${VERSION}" -o /out/gateway ./cmd/gateway

FROM node:${NODE_VERSION} AS web-builder
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

FROM alpine:${ALPINE_VERSION} AS runtime-base
RUN apk upgrade --no-cache && \
    apk add --no-cache ca-certificates && \
    addgroup -g 65532 -S nexusgrid && \
    adduser -u 65532 -S -G nexusgrid -H -D nexusgrid

FROM runtime-base AS controller
COPY --from=go-builder /out/controller /usr/local/bin/controller
USER 65532:65532
EXPOSE 9090 9091
ENTRYPOINT ["/usr/local/bin/controller"]

FROM runtime-base AS worker
COPY --from=go-builder /out/worker /usr/local/bin/worker
USER 65532:65532
EXPOSE 9092
ENTRYPOINT ["/usr/local/bin/worker"]

FROM runtime-base AS migrate
COPY --from=go-builder /out/migrate /usr/local/bin/migrate
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/migrate"]

FROM runtime-base AS gateway
COPY --from=go-builder /out/gateway /usr/local/bin/gateway
COPY --from=web-builder /web/dist /srv/nexusgrid/web
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/gateway", "--static-dir", "/srv/nexusgrid/web"]
