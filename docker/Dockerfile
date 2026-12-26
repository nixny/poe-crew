# Crew server – container image.
#
# Build from the repository root (the folder that holds go.mod and cmd/):
#   docker build -f docker/Dockerfile -t poecrew .
#   (with --build-arg VERSION=2.0.1 the program reports that version)
#
# The result is a single static program on a minimal base image. It runs as an unprivileged user and
# writes only to /data. HTTPS is not handled here; put Caddy (see compose.yaml) or another proxy in front.

# ---- build ----
# Runs on the build machine's own platform and cross-compiles (Go needs no emulation for that, which matters for
# arm64: compiling Tailscale under QEMU would take very long).
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
# Only the packages the server program needs (go list -deps ./cmd/poecrew-server | grep ^poecrew),
# so a change in the apps does not rebuild the image. A new package there makes this build fail loudly.
COPY cmd/poecrew-server ./cmd/poecrew-server
COPY server ./server
COPY tailnet ./tailnet
COPY media ./media
COPY triggers ./triggers
COPY gameplay ./gameplay
COPY crewstate ./crewstate
COPY titles ./titles
ARG VERSION=dev
# CGO off: a fully static binary that runs on any Linux, including the distroless base below.
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -tags ts_omit_webclient -trimpath -ldflags "-s -w -X poecrew/server.serverVersion=${VERSION}" \
      -o /out/poecrew ./cmd/poecrew-server
# Empty data folder owned by the run user: a new named volume copies this ownership, so the server can write to it.
RUN mkdir -p /out/data

# ---- run ----
# distroless/static: no shell, no package manager, but CA certificates (needed for the Discord login)
# and a "nonroot" user (uid 65532).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/poecrew /usr/local/bin/poecrew
COPY --from=build --chown=65532:65532 /out/data /data
ENV POECREW_LISTEN=0.0.0.0:8080 \
    POECREW_DATA=/data \
    POECREW_TRUSTED_PROXIES=caddy
VOLUME ["/data"]
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/poecrew"]
