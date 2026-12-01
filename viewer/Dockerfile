# syntax=docker/dockerfile:1
# SPDX-FileCopyrightText: 2026 Noschvie
# SPDX-License-Identifier: AGPL-3.0-or-later

# The build stage runs on the build platform and cross-compiles, so a
# multi-arch build (linux/amd64, linux/arm64) needs no emulation.
# The templ output (*_templ.go) is committed; CI checks that it is current.
FROM --platform=$BUILDPLATFORM golang:1.27.1-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
ARG TARGETOS TARGETARCH
ARG VERSION=dev
RUN mkdir -p /out \
    && CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
       go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
       -o /out/phylax-syslog-viewer ./cmd/phylax-syslog-viewer

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/phylax-syslog-viewer /phylax-syslog-viewer
EXPOSE 8090
USER nonroot:nonroot
# The binary queries its own /healthz (no shell or wget in the image).
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/phylax-syslog-viewer", "healthcheck"]
ENTRYPOINT ["/phylax-syslog-viewer"]
