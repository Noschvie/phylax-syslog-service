# Phylax Syslog Viewer

Read-only web GUI for the message database of the Phylax Syslog Service, in the look and feel of TasmoFleet and the PMSS API Tester. Design: [../docs/design/viewer-design-v0.2.md](../docs/design/viewer-design-v0.2.md).

Status: phase 2 (skeleton). Pages: **Overview** (service status, messages and errors of the last 24 hours, hourly chart, most active hosts, database size, health checks of the service) and **Messages** (filter by time range, host, severity, facility and tag, full-text search, paging). Sign-in (Keycloak) follows in phase 4; until then, publish the port only in a trusted network.

## Run

The viewer is part of the Compose file of the repository, as opt-in profile:

```bash
# .env: SYSLOG_DB_ENABLED=true, HEALTH_HOST=0.0.0.0 (for the service status card)
docker compose --profile viewer up -d
# http://<host>:8090
```

Image: `ghcr.io/noschvie/phylax-syslog-viewer:<tag>`, same tags as the service image (`latest`, `development`, release `2026.12.01.3`, …), `linux/amd64` and `linux/arm64`. Distroless, runs as non-root, built-in health check (`/phylax-syslog-viewer healthcheck`).

## Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `HTTP_ADDR` | `:8090` | Listen address |
| `DB_PATH` | `/var/lib/phylax/syslog.db` | Message database written by the service; opened read-only |
| `SYSLOG_SERVICE_URL` | (empty) | Base URL of the service's health endpoint, e.g. `http://syslog:8080`. Empty: no service status on the overview |
| `TZ` | `UTC` | Time zone of all times shown (Compose passes the `TZ` of `.env`) |

The container must run with the same UID/GID as the service (Compose: `USER_ID`/`GROUP_ID`): SQLite readers of a WAL database need write access to the `-shm` file. The database itself is opened with `mode=ro` and `query_only`; the viewer never writes.

When the database does not exist yet or has an unknown schema, the pages show a notice and `/healthz` answers 503 (the container becomes unhealthy, but keeps running and recovers as soon as the database appears).

## Endpoints

| Path | Description |
| --- | --- |
| `/` | Overview |
| `/messages` | Message list. Query: `range` (`15m`, `1h`, `24h`, `7d`, `all`), `host`, `sev` (0-7, this severity or worse), `fac`, `tag`, `q` (full text, every word as prefix), `before`/`after` (paging) |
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
| `internal/web/` | Handlers, templ templates, view models, `static/` |

Rules:

- The schema is the contract in [../docs/database.md](../docs/database.md). The store tests run against the fixture database, so a schema change in the service that breaks the viewer fails CI.
- `static/app.css` is the stylesheet of the PMSS API Tester (commit 9672ded) plus a "Viewer components" section. Font sizes only through the type tokens; `typography_test.go` checks this and that templates have no `style` attributes.
- Search texts are user input and are never logged.

CI (`test.yml`, job `viewer`): `go mod tidy -diff`, generated templates up to date, `gofmt`, `go vet`, `go test -race`, build.

## License

Copyright (C) 2026 Noschvie. AGPL-3.0-or-later, see [../LICENSE](../LICENSE). Bundled: Geist fonts (SIL OFL 1.1, `static/geist-OFL.txt`), htmx (Zero-Clause BSD, `static/HTMX-LICENSE.txt`).
