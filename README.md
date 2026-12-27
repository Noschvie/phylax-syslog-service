# Phylax Syslog Service

[![Tests](https://github.com/Noschvie/phylax-syslog-service/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/Noschvie/phylax-syslog-service/actions/workflows/test.yml)
[![Docker](https://github.com/Noschvie/phylax-syslog-service/actions/workflows/docker-build.yml/badge.svg?branch=main)](https://github.com/Noschvie/phylax-syslog-service/actions/workflows/docker-build.yml)
[![Go](https://img.shields.io/badge/Go-1.26%2B-00ADD8)](https://go.dev/)
[![Node.js](https://img.shields.io/badge/Node.js-26%2B-339933)](https://nodejs.org/) (development only)
[![License: AGPL-3.0-or-later](https://img.shields.io/badge/License-AGPL--3.0--or--later-blue)](LICENSE)

Syslog server for the home network, with a web GUI and Tasmota device names. The **service** receives syslog messages via UDP, writes one log file per host, rotates and compresses the files. The **Phylax Syslog Viewer** shows the messages in the browser: search, filters, live view and charts.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/viewer-messages-dark.png">
  <img src="docs/images/viewer-messages-light.png" alt="Phylax Syslog Viewer: message list with host, Tasmota device name, severity and message">
</picture>

Small multi-arch images (`linux/amd64`, `linux/arm64`, distroless, no shell) are published to the GitHub Container Registry, so the service runs on x86 servers as well as on a Raspberry Pi.

> **Note:** Node.js is only required for **development tooling** (ESLint, Prettier, contract tests with Jest). The service and viewer are written in Go and don't require Node.js at runtime or in production.

## Features

- **UDP syslog receiver** on port 514 (configurable)
- **Parsers** for RFC 5424, RFC 3164 and the Phylax ISO format, with a raw fallback for anything else
- **One file per host** (`<hostname>.log`), file names sanitized against path traversal
- **Rotation** daily and when a size limit is reached, followed by **ZIP compression**
- **Retention**: rotated files and archives are deleted after a configurable number of days
- **Message database** (optional): all messages additionally in SQLite, as data source for the Phylax Syslog Viewer
- **Phylax Syslog Viewer** (optional, own container): web GUI with message list, full-text search, live view, hosts and charts, see [below](#phylax-syslog-viewer)
- **Tasmota device names** (optional): readable names next to the hostnames, read from the Tasmota discovery via MQTT, see [Using it with Tasmota](#using-it-with-tasmota)
- **Buffered writes** with a configurable flush interval
- **Monitoring**: `/health` with detailed checks for the Docker health check and Uptime Kuma, `/metrics` in Prometheus format, optional **UDP heartbeat**
- **Structured JSON logging** of the service itself (`log/slog`, `LOG_FORMAT=text` for development)
- **Graceful shutdown** that flushes all buffers before exit

## Phylax Syslog Viewer

| Overview | Hosts |
| --- | --- |
| [![Overview with messages per hour and per day](docs/images/viewer-overview.png)](docs/images/viewer-overview.png) | [![Hosts with device names, tags and last message](docs/images/viewer-hosts.png)](docs/images/viewer-hosts.png) |
| **Live view, dark theme** | **Phone** |
| [![Live view in the dark theme](docs/images/viewer-live-dark.png)](docs/images/viewer-live-dark.png) | [<img src="docs/images/viewer-phone.png" alt="Message list on a phone" width="220">](docs/images/viewer-phone.png) |

- **Messages:** filter by time, host, severity, facility and tag, full-text search; the detail page shows JSON formatted and the messages before and after
- **Live:** new messages within about a second, with pause and filters
- **Overview and hosts:** messages per hour and per day, most active hosts, hosts that went quiet
- **Service:** health checks of the syslog service and state of the MQTT broker
- Works on desktop, tablet and phone, in light and dark
- Sign-in with Keycloak is optional. Without it everyone who reaches the port can read the messages, so keep it inside your network.

Configuration and details: [viewer/README.md](viewer/README.md). The screenshots show invented demo data.

## Quick Start (Docker)

```bash
git clone https://github.com/Noschvie/phylax-syslog-service.git
cd phylax-syslog-service
cp .env.example .env
mkdir -p volumes/logs volumes/service-log volumes/data   # owned by UID 1000, or set USER_ID/GROUP_ID
```

In `.env`, set your time zone and enable the message database and the status page for the viewer:

```bash
TZ=Europe/Vienna
SYSLOG_DB_ENABLED=true
HEALTH_HOST=0.0.0.0
```

```bash
# Pre-built images from GHCR, version from IMAGE_TAG in .env (default: latest release)
docker compose --profile viewer up -d
docker compose ps        # becomes "healthy" after ~10 s
```

Open `http://<host>:8090`. Only the log files, without web GUI: skip the two settings above and run `docker compose up -d`.

`docker-compose_dev.yml` builds both images from source instead. Image tags and production setup: [docs/deployment.md](docs/deployment.md).

Send a test message and look at the result:

```bash
echo "<14>Nov 30 21:00:00 testhost MyApp: Hello World" | nc -u -w1 127.0.0.1 514
cat volumes/logs/testhost.log
```

## Using it with Tasmota

**1. Send the logs.** In the console of the device (or via MQTT to all devices), with the address of your Docker host:

```text
Backlog LogHost 192.168.1.10; LogPort 514; SysLog 2
```

`SysLog 2` sends errors and information, `SysLog 3` also debug messages, `SysLog 0` turns it off.

**2. Show device names.** Syslog only carries the hostname. Tasmota also announces every device via MQTT, and the viewer reads the names from there:

| Without MQTT | With MQTT |
| --- | --- |
| `tasmota-5C1A20-6688` | `tasmota-5C1A20-6688` **Washing Machine** |

Add your broker to `.env` and start again with `docker compose --profile viewer up -d`:

```bash
MQTT_BROKER=192.168.1.10
MQTT_USERNAME=phylax-viewer
MQTT_PASSWORD=...
```

The name is the *Device Name* of the device (*Configuration → Other*). New and renamed devices appear without a restart. Requirements: `SetOption19 0` on the devices, a broker with MQTT 5 (e.g. Mosquitto 1.6 or newer) and read access to `tasmota/discovery/+/config`. The viewer only reads, it never sends commands. If no names appear, the page *Service* shows the state of the connection; more in [viewer/README.md](viewer/README.md#device-names-tasmota-discovery-via-mqtt).

## Development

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
