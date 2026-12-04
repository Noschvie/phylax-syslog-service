# syntax=docker/dockerfile:1
# SPDX-FileCopyrightText: 2026 Noschvie
# SPDX-License-Identifier: AGPL-3.0-or-later

# Phylax Syslog Service (production image).
#
# The build stage runs on the build platform and cross-compiles, so a
# multi-arch build (linux/amd64, linux/arm64) needs no emulation.
# CGO is off: the SQLite driver (modernc.org/sqlite) is pure Go.
FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY . .
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN mkdir -p /out/var/log/syslog /out/var/log/phylax-service /out/var/lib/phylax \
    && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
       go build -trimpath -ldflags="-s -w -X main.Version=${VERSION}" \
       -o /out/phylax-syslog-service ./cmd/phylax-syslog-service

# Minimal runtime image: no shell, no package manager.
FROM gcr.io/distroless/static-debian13:nonroot

# Log and data directories (the runtime image has no shell for mkdir).
# Owned by UID 1000, which matches the default USER_ID/GROUP_ID of the
# Compose files and the bind-mounted volumes.
COPY --from=build --chown=1000:1000 /out/var/log/syslog /var/log/syslog
COPY --from=build --chown=1000:1000 /out/var/log/phylax-service /var/log/phylax-service
COPY --from=build --chown=1000:1000 /out/var/lib/phylax /var/lib/phylax
COPY --from=build /out/phylax-syslog-service /phylax-syslog-service

# TZ works without extra packages: the base image ships /usr/share/zoneinfo
USER 1000:1000

# Syslog UDP port and health/metrics port
# (8091 listens on 127.0.0.1 only, unless HEALTH_HOST is set)
EXPOSE 514/udp 8091/tcp

# The binary queries its own /health (no shell or wget in the image).
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/phylax-syslog-service", "healthcheck"]

ENTRYPOINT ["/phylax-syslog-service"]
