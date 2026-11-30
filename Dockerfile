# syntax=docker/dockerfile:1
# Separate image for the Go administration panel; does NOT package EasyDNS Rust.
FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
ARG BUILD_ID=""
ARG VERSION="0.1.2-1"
ENV CGO_ENABLED=0 GOOS=linux GOPROXY=off GOTOOLCHAIN=local
RUN set -eu; \
    if [ -z "$BUILD_ID" ]; then BUILD_ID="$(date -u +%Y%m%dT%H%M%S)-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"; fi; \
    go build -trimpath -buildvcs=false \
      -ldflags="-s -w -X main.version=$VERSION -X git.linuxiarz.pl/gru/EasyDNS-Web/internal/server.BuildID=$BUILD_ID" \
      -o /easydns-ui ./cmd/easydns-ui

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && \
    addgroup -S -g 10001 easydns-ui && \
    adduser -S -D -H -u 10001 -G easydns-ui easydns-ui && \
    mkdir -p /var/lib/easydns-ui && chown 10001:10001 /var/lib/easydns-ui
COPY --from=build --chown=10001:10001 /easydns-ui /usr/local/bin/easydns-ui
USER 10001:10001
WORKDIR /var/lib/easydns-ui
EXPOSE 8088
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget -q -T 3 -O /dev/null http://127.0.0.1:8088/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/easydns-ui"]
