# SPDX-FileCopyrightText: 2026 Noschvie
# SPDX-License-Identifier: AGPL-3.0-or-later

# Multi-stage build for Go service (production image)
# Build stage: compile the Go binary with minimal dependencies
FROM golang:1.27.1-alpine AS builder

WORKDIR /app

# Copy Go module files
COPY go.mod go.sum ./

# Download dependencies
RUN go mod download && \
    go mod verify

# Copy source code
COPY . .

# Build Go binary (disable CGO for maximum portability)
# Strip debug info and optimize for size
ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILD_TIME=unknown

RUN CGO_ENABLED=0 GOOS=linux go build \
    -ldflags="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT} -X main.BuildTime=${BUILD_TIME}" \
    -o phylax-syslog-service \
    ./cmd/phylax-syslog-service

# Production stage: minimal distroless image (no shell, no package manager)
# Uses distroless base image for maximum security and smallest image size
FROM gcr.io/distroless/base-debian13:nonroot

# Version shown in /health and /metrics (set by build workflow from image tag)
ARG APP_VERSION=dev
ENV APP_VERSION=${APP_VERSION}

WORKDIR /app

# Copy binary from builder stage
COPY --from=builder /app/phylax-syslog-service /app/phylax-syslog-service

# Create log and data directories with proper ownership
# distroless runs as nonroot user (UID 65532)
# Use mkdir in a build script since distroless has no shell at runtime
RUN mkdir -p /var/log/syslog /var/lib/phylax && \
    chown -R 65532:65532 /var/log/syslog /var/lib/phylax && \
    chmod 755 /var/log/syslog /var/lib/phylax

# Expose syslog UDP port and health/metrics port
# (8091 listens on 127.0.0.1 by default, unless HEALTH_HOST is set)
EXPOSE 514/udp 8091/tcp

# Health check using curl from distroless (available in base-debian13)
# Checks the /health endpoint with a 3-second timeout
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/busybox/wget", "-q", "-T", "3", "-O", "/dev/null", "http://127.0.0.1:${HEALTH_PORT:-8091}/health"]

# Run as nonroot user (distroless default)
USER nonroot

# Start application directly (no init system needed with distroless)
ENTRYPOINT ["/app/phylax-syslog-service"]
