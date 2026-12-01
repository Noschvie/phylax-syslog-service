# Phylax Syslog Viewer

Read-only web GUI for the message database of the Phylax Syslog Service, in the look and feel of TasmoFleet and the PMSS API Tester. Design: [../docs/design/viewer-design-v0.2.md](../docs/design/viewer-design-v0.2.md).

Status: phase 3. Pages:

- **Overview:** service status, messages and errors of the last 24 hours, hourly chart, most active hosts, database size, health checks of the service.
- **Messages:** filter by time range, host, severity, facility and tag, full-text search, paging. The time of a row opens the detail page.
- **Message detail:** all stored fields, reception and message time with their difference, multi-line text with its line breaks, structured data, and the up to 25 messages of the same host before and after.
- **Live:** new messages appear at the top as they arrive (about one second), filtered by host, severity and text; pause and resume; the page keeps the latest 500 rows.
- **Hosts:** every sender with last sender address, first and last seen, message count and severity of the last message; hosts without a message for `HOST_QUIET_AFTER` are marked as quiet.

Sign-in (Keycloak) follows in phase 4; until then, publish the port only in a trusted network.

## Run

The viewer is part of the Compose file of the repository, as opt-in profile:

```bash
# .env: SYSLOG_DB_ENABLED=true, HEALTH_HOST=0.0.0.0 (for the service status card)
docker compose --profile viewer up -d
# http://<host>:8090
```

Image: `ghcr.io/noschvie/phylax-syslog-viewer:<tag>`, same tags as the service image (`latest`, `development`, release `2026.12.01.5`, …); `IMAGE_TAG` in `.env` selects the version of both, `linux/amd64` and `linux/arm64`. Distroless, runs as non-root, built-in health check (`/phylax-syslog-viewer healthcheck`).

## Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `HTTP_ADDR` | `:8090` | Listen address |
| `DB_PATH` | `/var/lib/phylax/syslog.db` | Message database written by the service; opened read-only |
| `SYSLOG_SERVICE_URL` | (empty) | Base URL of the service's health endpoint, e.g. `http://phylax-syslog:8080`. Empty: no service status on the overview |
| `TZ` | `UTC` | Time zone of all times shown (Compose passes the `TZ` of `.env`) |
| `LIVE_POLL_INTERVAL` | `1s` | How often the live view reads new messages (Go duration, 100ms to 1m) |
| `HOST_QUIET_AFTER` | `24h` | Hosts without a message for this long are marked as quiet (Go duration) |

The container must run with the same UID/GID as the service (Compose: `USER_ID`/`GROUP_ID`): SQLite readers of a WAL database need write access to the `-shm` file. The database itself is opened with `mode=ro` and `query_only`; the viewer never writes.

When the database does not exist yet or has an unknown schema, the pages show a notice and `/healthz` answers 503 (the container becomes unhealthy, but keeps running and recovers as soon as the database appears).

## Endpoints

| Path | Description |
| --- | --- |
| `/` | Overview |
| `/messages` | Message list. Query: `range` (`15m`, `1h`, `24h`, `7d`, `all`), `host`, `sev` (0-7, this severity or worse), `fac`, `tag`, `q` (full text, every word as prefix), `before`/`after` (paging) |
| `/messages/{id}` | Message detail with context; 404 when retention has deleted the message |
| `/hosts` | Host list |
| `/live` | Live view. Query: `host`, `sev`, `q` (every word must occur in message, tag or host name) |
| `/live/stream` | Server-sent events for the live view (same query); one event per message with the rendered table row and the message id |
| `/healthz` | JSON `{"status":"ok"\|"fail", …}`, 503 when the database cannot be read |
| `/static/…` | CSS, fonts, htmx |

All responses carry a strict Content Security Policy (no inline scripts or styles), `X-Frame-Options: DENY`, `nosniff` and `Referrer-Policy: same-origin`.

## Development

Requirements: Go 1.26 or later, Node.js 26 (for the test fixture).

```bash
# once, in the repository root: contract fixture written by the real DB writer
npm ci && npm run fixture:db

cd viewer
go generate ./...          # templ → *_templ.go (commit the output)
go test -race ./...
go run ./cmd/phylax-syslog-viewer   # DB_PATH=../build/fixture/syslog.db
```

| Path | Content |
| --- | --- |
| `cmd/phylax-syslog-viewer/` | Entry point, `version` and `healthcheck` subcommands, graceful shutdown |
| `internal/config/` | Environment variables |
| `internal/store/` | Read-only database access, schema check, queries (keyset paging, FTS5) |
| `internal/service/` | Client for the service's `/health` |
| `internal/live/` | Live view: one poller for all browsers, fan-out, filter |
| `internal/web/` | Handlers, templ templates, view models, server-sent events, `static/` |

Rules:

- The schema is the contract in [../docs/database.md](../docs/database.md). The store tests run against the fixture database, so a schema change in the service that breaks the viewer fails CI.
- `static/app.css` is the stylesheet of the PMSS API Tester (commit 9672ded) plus a "Viewer components" section. Font sizes only through the type tokens; `typography_test.go` checks this and that templates have no `style` attributes.
- Search texts are user input and are never logged.

## Live view

One poller per viewer process reads `WHERE id > last` every `LIVE_POLL_INTERVAL` and hands new messages to all open live views; each applies its own filter in memory. The number of database queries does not grow with the number of browsers. Without open live views the poller only follows the newest id (an index lookup).

A new connection starts with the matching messages among the latest 1,000. Every event carries the message id; after a lost connection the browser reconnects (3 s) and sends the last id, and the stream continues from there without gaps. A browser that falls far behind is disconnected and catches up the same way. At most 100 live views can be open at the same time.

Behind a reverse proxy (Nginx Proxy Manager), buffering must be off for `/live/stream`; the viewer sends `X-Accel-Buffering: no`, which nginx honours. A comment line every 15 s keeps idle connections open.

CI (`test.yml`, job `viewer`): `go mod tidy -diff`, generated templates up to date, `gofmt`, `go vet`, `go test -race`, build.

## License

Copyright (C) 2026 Noschvie. AGPL-3.0-or-later, see [../LICENSE](../LICENSE). Bundled: Geist fonts (SIL OFL 1.1, `static/geist-OFL.txt`), htmx (Zero-Clause BSD, `static/HTMX-LICENSE.txt`).
