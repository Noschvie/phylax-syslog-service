# SPDX-FileCopyrightText: 2026 Noschvie
# SPDX-License-Identifier: AGPL-3.0-or-later

# Multi-stage build for smaller image size
FROM node:26-alpine AS builder

WORKDIR /app

# Copy package files
COPY package*.json ./

# Install production dependencies only
RUN npm ci --omit=dev && \
    npm cache clean --force

# Production image
FROM node:26-alpine

# Version shown in /health and /metrics (set by the build workflow from the image tag)
ARG APP_VERSION=dev
ENV APP_VERSION=${APP_VERSION}

WORKDIR /app

# dumb-init: forwards signals to Node.js (graceful shutdown)
# tzdata:    allows the time zone to be set via the TZ environment variable
RUN apk add --no-cache \
    dumb-init \
    tzdata

# Application files belong to root and are read-only for the service user
COPY --from=builder /app/node_modules ./node_modules
COPY --from=builder /app/package*.json ./
COPY src/ ./src/

# Log directory, writable only for the service user.
# The base image provides the unprivileged user "node" (UID/GID 1000), which
# matches the default USER_ID/GROUP_ID of the Compose files.
RUN mkdir -p /var/log/syslog /var/lib/phylax && \
    chown node:node /var/log/syslog /var/lib/phylax && \
    chmod 755 /var/log/syslog /var/lib/phylax

USER node

# Expose syslog UDP port and the health/metrics port
# (8080 listens on 127.0.0.1 only, unless HEALTH_HOST is set)
EXPOSE 514/udp 8080/tcp

# Health check via the internal endpoint (BusyBox wget, no extra package needed).
# wget exits with 1 on connection errors and on HTTP status >= 400 (503 = fail).
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -q -T 3 -O /dev/null "http://127.0.0.1:${HEALTH_PORT:-8080}/health" || exit 1

# Use dumb-init to handle signals properly
ENTRYPOINT ["dumb-init", "--"]

# Start application
CMD ["node", "src/index.js"]
