# Phylax Syslog Service

[![Tests](https://github.com/Noschvie/phylax-syslog-service/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/Noschvie/phylax-syslog-service/actions/workflows/test.yml)
[![Docker](https://github.com/Noschvie/phylax-syslog-service/actions/workflows/docker-build.yml/badge.svg?branch=main)](https://github.com/Noschvie/phylax-syslog-service/actions/workflows/docker-build.yml)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8)](https://go.dev/)
[![Node.js](https://img.shields.io/badge/Node.js-26%2B-339933)](https://nodejs.org/) (development only)
[![License: AGPL-3.0-or-later](https://img.shields.io/badge/License-AGPL--3.0--or--later-blue)](LICENSE)

Containerized syslog receiver written in Go. It listens for syslog messages via UDP, writes them into one log file per sending host, rotates the files daily and by size, and compresses rotated files to ZIP.

Small multi-arch images (`linux/amd64`, `linux/arm64`, distroless, no shell) are published to the GitHub Container Registry, so the service runs on x86 servers as well as on a Raspberry Pi.

> **Note:** Node.js is only required for **development tooling** (ESLint, Prettier, contract tests with Jest). The service and viewer are written in Go and don't require Node.js at runtime or in production.

## Features

- **UDP syslog receiver** on port 514 (configurable)
- **Parsers** for RFC 5424, RFC 3164 and the Phylax ISO format, with a raw fallback for anything else
- **One file per host** (`<hostname>.log`), file names sanitized against path traversal
- **Rotation** daily and when a size limit is reached, followed by **ZIP compression**
- **Retention**: rotated files and archives are deleted after a configurable number of days
- **Message database** (optional): all messages additionally in SQLite, as data source for the Phylax Syslog Viewer
- **Phylax Syslog Viewer** (optional, own container): read-only web GUI with overview, message list, full-text search, message detail, live view and host list, sign-in with Keycloak ([viewer/README.md](viewer/README.md))
- **Buffered writes** with a configurable flush interval
- **Monitoring**: `/health` with detailed checks for the Docker health check and Uptime Kuma, `/metrics` in Prometheus format, optional **UDP heartbeat**
- **Structured JSON logging** of the service itself (`log/slog`, `LOG_FORMAT=text` for development)
- **Graceful shutdown** that flushes all buffers before exit

## Quick Start (Docker)

```bash
git clone https://github.com/Noschvie/phylax-syslog-service.git
cd phylax-syslog-service
cp .env.example .env

# In .env set your time zone, e.g. TZ=Europe/Vienna
mkdir -p volumes/logs

# Pre-built images from GHCR, version from IMAGE_TAG in .env (default: latest release)
docker compose up -d
docker compose ps        # becomes "healthy" after ~10 s
```

With the web GUI: set `SYSLOG_DB_ENABLED=true` and `HEALTH_HOST=0.0.0.0` in `.env`, then `docker compose --profile viewer up -d` and open `http://<host>:8090`. `docker-compose_dev.yml` builds both images from source instead. Image tags and production setup: [docs/deployment.md](docs/deployment.md).

Send a test message and look at the result:

```bash
echo "<14>Nov 30 21:00:00 testhost MyApp: Hello World" | nc -u -w1 127.0.0.1 514
cat volumes/logs/testhost.log
```

For local development without Docker see [docs/development.md](docs/development.md).

## Documentation

| Document | Content |
| --- | --- |
| [docs/architecture.md](docs/architecture.md) | Components, data flow, parsing, file rotation, shutdown |
| [docs/configuration.md](docs/configuration.md) | All environment variables, `.env` setup, time zones |
| [docs/deployment.md](docs/deployment.md) | Docker images and tags, Compose, health check, permissions, troubleshooting |
| [docs/database.md](docs/database.md) | Message database: schema, access rules, retention, size |
| [docs/monitoring.md](docs/monitoring.md) | `/health` checks, `/metrics`, Prometheus scrape config and alerts, Uptime Kuma |
| [docs/development.md](docs/development.md) | Local setup, scripts, tests, CI/CD, release process |
| [docs/roadmap.md](docs/roadmap.md) | Open issues and planned features |
| [viewer/README.md](viewer/README.md) | Phylax Syslog Viewer: configuration, endpoints, development |
| [docs/design/viewer-design-v0.2.md](docs/design/viewer-design-v0.2.md) | Design of the web GUI, Phylax Syslog Viewer |
| [docs/requirements/responsive-web-gui.md](docs/requirements/responsive-web-gui.md) | Requirements of the web GUI on desktop, iPad and phone (older versions in `archive/`) |
| [docs/design/service-go-design-v0.2.md](docs/design/service-go-design-v0.2.md) | Port of the service from Node.js to Go |
| [docs/go-port/](docs/go-port/README.md) | Working documents and status reports of the port |
| [CHANGELOG.md](CHANGELOG.md) | Release history |

## License

Copyright (C) 2026 Noschvie

This program is free software: you can redistribute it and/or modify it under the terms of the GNU Affero General Public License as published by the Free Software Foundation, either version 3 of the License, or (at your option) any later version.

This program is distributed in the hope that it will be useful, but WITHOUT ANY WARRANTY; without even the implied warranty of MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the [GNU Affero General Public License](LICENSE) for more details.

SPDX-License-Identifier: `AGPL-3.0-or-later`
