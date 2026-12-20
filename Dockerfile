# Multi-stage Dockerfile for the Blip server.
# Produces a minimal, non-root production image.

# Stage 1: build
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS builder

WORKDIR /build

# Dependencies are copied first so the download layer is cached independently
# of source changes.
COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY . .

RUN sh scripts/notices.sh

ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown
ARG TARGETOS
ARG TARGETARCH

# -trimpath strips filesystem paths; -s -w drops the symbol and DWARF tables.
RUN --mount=type=cache,id=blip-go-build-${TARGETOS}-${TARGETARCH},target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build \
    -trimpath \
    -ldflags="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.BuildTime=${BUILD_TIME}" \
    -o blip \
    ./cmd/server

# Stage 2: runtime
FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e

# The pinned image can predate package fixes on the same Alpine branch.
RUN apk upgrade --no-cache && \
    apk add --no-cache tzdata && \
    addgroup -g 1000 blip && \
    adduser -D -u 1000 -G blip blip

WORKDIR /app
ARG VERSION=dev
ARG COMMIT=unknown
LABEL org.opencontainers.image.version=$VERSION org.opencontainers.image.revision=$COMMIT
COPY --from=builder /build/blip /build/licenses.txt ./

USER blip

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD ["busybox", "wget", "-Y", "off", "-q", "--spider", "http://127.0.0.1:8080/"]

ENTRYPOINT ["/app/blip"]
