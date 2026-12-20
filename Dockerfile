# Multi-stage Dockerfile for the Blip server.
# Produces a minimal, non-root production image.

# Stage 1: build
FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS builder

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
FROM alpine:3.24@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf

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
