# KubeGuard gateway image (week 6): the gateway plus the kubernetes-mcp-server binary it runs as a
# stdio child. Multi-arch (linux/amd64, linux/arm64); the Go build cross-compiles on the build host.
#
#   docker build -t kubeguard-gateway:dev gateway
#
# The upstream release has no checksum file, so the SHA-256 of each binary is pinned here. When
# bumping UPSTREAM_VERSION, update both sums and re-run `make pins` (tool definitions may change).

FROM --platform=$BUILDPLATFORM golang:1.27 AS build
ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev
ARG UPSTREAM_VERSION=0.1.3
ARG UPSTREAM_SHA256_AMD64=363e43a7d865ad2d487f88a827b7d37cdd5b56b4ca6fd86affcd0e231a4104a6
ARG UPSTREAM_SHA256_ARM64=262d3f3d7800b88574b6be30c1cb4663f81481fa12bd41e02c10d43a66069d3e

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/gateway ./cmd/gateway

RUN set -eu; \
    case "$TARGETARCH" in \
      amd64) sum="$UPSTREAM_SHA256_AMD64" ;; \
      arm64) sum="$UPSTREAM_SHA256_ARM64" ;; \
      *) echo "no pinned kubernetes-mcp-server checksum for $TARGETARCH" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /out/kubernetes-mcp-server \
      "https://github.com/containers/kubernetes-mcp-server/releases/download/v${UPSTREAM_VERSION}/kubernetes-mcp-server-linux-${TARGETARCH}"; \
    echo "$sum  /out/kubernetes-mcp-server" | sha256sum -c -; \
    chmod 0555 /out/kubernetes-mcp-server /out/gateway

# Static binaries only: no shell, no package manager, runs as uid 65532.
FROM gcr.io/distroless/static-debian12:nonroot
ARG VERSION=dev
LABEL org.opencontainers.image.title="kubeguard-gateway" \
      org.opencontainers.image.description="Policy-enforcing MCP gateway for Kubernetes ops agents" \
      org.opencontainers.image.source="https://github.com/AnishCoder2006/KubeGaurd" \
      org.opencontainers.image.version="${VERSION}"
COPY --from=build /out/gateway /usr/local/bin/kubeguard-gateway
COPY --from=build /out/kubernetes-mcp-server /usr/local/bin/kubernetes-mcp-server
# kubernetes-mcp-server keeps a discovery cache under $HOME; the chart mounts an emptyDir at /tmp.
ENV HOME=/tmp
USER 65532:65532
EXPOSE 8080 8090
ENTRYPOINT ["/usr/local/bin/kubeguard-gateway"]
