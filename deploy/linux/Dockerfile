# Multi-stage production Dockerfile for headless skeind (zero CGo, zero GUI, zero telemetry).
# Build from repository root:
#   docker build -f deploy/linux/Dockerfile -t skeind:latest .

FROM golang:1.25-bookworm AS builder

# go.mod requires Go 1.27.3; GOTOOLCHAIN=auto lets the Go toolchain fetch it cleanly.
ENV GOTOOLCHAIN=auto \
    CGO_ENABLED=0

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/skeind ./cmd/skeind

FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        curl \
        git \
        openssh-client \
    && rm -rf /var/lib/apt/lists/*

# Create dedicated non-root runtime user (UID/GID 10001) and state/workspace directories.
RUN groupadd --gid 10001 skein \
    && useradd --uid 10001 --gid 10001 --home-dir /data/skein --shell /bin/bash --no-create-home skein \
    && mkdir -p /data/skein /workspaces \
    && chown -R skein:skein /data/skein /workspaces \
    && chmod 0700 /data/skein

COPY --from=builder /out/skeind /usr/local/bin/skeind

USER skein:skein
WORKDIR /workspaces

ENV SKEIN_HOME=/data/skein

VOLUME ["/data/skein", "/workspaces"]
EXPOSE 49280

HEALTHCHECK --interval=15s --timeout=5s --start-period=10s --retries=3 \
    CMD /bin/sh -c 'addr="$(sed -nE "s/.*\"listen_addr\"[[:space:]]*:[[:space:]]*\"([^\"]*)\".*/\1/p" "${SKEIN_HOME:-/data/skein}/daemon.json" 2>/dev/null | head -n1)"; [ -n "$addr" ] && curl -fsS --noproxy "*" --max-time 3 "http://${addr}/healthz" >/dev/null'

ENTRYPOINT ["/usr/local/bin/skeind"]
CMD ["-listen", "127.0.0.1:49100", "-wss-listen", "0.0.0.0:49280"]
