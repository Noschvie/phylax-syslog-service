# Phylax Syslog Viewer – Design Document

**Version:** 0.2
**Date:** 1 December 2026
**Status:** Decisions of version 0.1 taken (section 11); basis for phase 1

**Changes from 0.1:** name Phylax Syslog Viewer (image `phylax-syslog-viewer`, folder `viewer/`), Keycloak sign-in as in the PMSS API Tester with client role `syslog-viewer`, word and prefix full-text search, database retention 14 days, times in the time zone of the container (`TZ`, same as the service), port 8090.

---

## 1. Objective

The Phylax Syslog Viewer is a read-only web interface for the messages received by the Phylax Syslog Service.

Objectives:

- Find messages quickly: filter by time, host, severity, facility and tag, full-text search.
- Follow incoming messages live.
- Show which hosts send messages and which have gone quiet.
- Show the state of the service (health, throughput, errors) at a glance.

The log files written by the service remain the primary archive. The viewer works on a SQLite database that the service writes in addition to the files.

### 1.1 Scope Exclusions

The viewer is explicitly:

- not a SIEM and not an alerting system (alerts come from Prometheus, see [monitoring.md](../monitoring.md)),
- not a configuration interface for the service,
- not able to modify or delete messages,
- not a parser: it shows what the service parsed and stored,
- not a replacement for the log files and their retention.

## 2. Version 1 Scope

Version 1 contains:

- Overview page with service status and key figures,
- message list with filters, full-text search and paging,
- message detail with all stored fields and the surrounding messages of the same host,
- live view of incoming messages,
- host list,
- sign-in with Keycloak (SSO, realm `Tasmofleet`) and the role `syslog-viewer`,
- light and dark theme.

Version 1 is strictly read-only.

## 3. Architecture

### 3.1 Overview

```
                     ┌──────────────────────────────┐
 UDP 514  ─────────▶ │ phylax-syslog-service (Node) │──▶ /var/log/syslog   (files, unchanged)
                     │  + database writer           │
                     └──────────────┬───────────────┘
                                    │ write (single writer)
                                    ▼
                          syslog.db  (SQLite, WAL)          shared volume
                                    ▲
                                    │ read-only
                     ┌──────────────┴───────────────┐
 Browser ◀── HTTP ── │ phylax-syslog-viewer (Go)       │ ── GET /health, /metrics ──▶ service
                     │  templ + HTMX, SSE           │      (internal Compose network)
                     └──────────────────────────────┘
```

| Component | Responsibility |
| --- | --- |
| `phylax-syslog-service` | Receives and parses messages, writes files (as today) and **additionally** the database. Owns the schema, migrations and the database retention. |
| `phylax-syslog-viewer` | Reads the database, renders the pages, streams new messages to the browser, shows the service health. Never writes to the database. |

### 3.2 Database as the Contract

The two containers share the SQLite database file; the schema is the interface between them (section 4).

Alternative considered: the service exposes a REST API and WebSocket, the viewer only calls it.

| | Shared database (chosen) | REST API in the service |
| --- | --- | --- |
| Code in the Node service | Writer only | Writer, query API, filters, paging, auth, WebSocket |
| Coupling | Schema | API contract plus availability: the viewer fails when the service restarts |
| Query flexibility | Full SQL in the viewer | Every filter needs an API change |
| Load on the receiver | Queries run in the viewer process | Queries run in the process that must not miss UDP packets |
| Constraint | Both containers on the same host and local file system | none |

The decisive points: the receiver stays small and is not slowed down by searches, and the viewer can evolve without changing the service. The constraint is acceptable for the intended single-host deployment.

### 3.3 SQLite Usage

- **Journal mode WAL:** one writer and any number of readers at the same time; readers never block the writer.
- **Single writer:** only the service writes. It batches inserts in one transaction per flush.
- **Write interval:** separate from the file flush, default 1 s (`SYSLOG_DB_FLUSH_INTERVAL`), so the live view is at most about 2 s behind.
- **Pragmas (writer):** `journal_mode=WAL`, `synchronous=NORMAL`, `busy_timeout=5000`, `auto_vacuum=INCREMENTAL` (set at creation), `foreign_keys=ON`.
- **Reader:** opens the file with `mode=ro` and `busy_timeout`. WAL readers need access to the `-shm` file, so both containers run as the same UID (1000) and the viewer mounts the volume read-write while opening the database read-only. To be verified in phase 1.
- **Storage:** local file system only. SQLite locking does not work reliably on NFS or SMB shares.
- **Drivers:**
  - Node: the built-in `node:sqlite` module (Node 26), no native dependency. To be verified in phase 1; fallback `better-sqlite3`.
  - Go: `modernc.org/sqlite` (pure Go). It keeps `CGO_ENABLED=0`, the static binary and the distroless image of the product family.

### 3.4 Product Family and UI

The viewer follows the look and feel of TasmoFleet and the PMSS API Tester and appears as another module of the same product family. It adopts from the PMSS API Tester:

- technology: Go, `templ` for HTML components, HTMX 2.x, `htmx-ext-sse` for the live view, no JavaScript build chain,
- `app.css` with the design tokens of the TasmoFleet design system (colours, radius, shadow, type tokens `--fs-*`), light and dark theme via `data-theme`,
- self-hosted Geist and Geist Mono fonts,
- layout: fixed sidebar (brand mark, navigation caption, navigation, version label), top bar (breadcrumbs, user, sign-in/out, theme toggle), page heading with eyebrow, title and subtitle, status cards,
- the typography rules and their enforcement test (`gui-typography.md`, `typography_test.go`): font sizes only from tokens, weights 400/500/600, no inline styles,
- the Keycloak integration of `internal/auth` (section 6).

The shared files are copied into `viewer/` with a note of their origin (repository and commit). Extracting them into a shared module is a later option once a third module exists.

Mock-up of the message list:

```
┌──────────────┬──────────────────────────────────────────────────────────────────────┐
│ [S] PHYLAX   │ Phylax Syslog / Messages                         alice  [Log out] ◐  │
│     Syslog   ├──────────────────────────────────────────────────────────────────────┤
│              │ SYSLOG                                                               │
│ WORKSPACE    │ Messages                                              [● Live]       │
│ ▦ Overview   │ 12,480 messages in the last 24 h                                     │
│ ≡ Messages   │                                                                      │
│ ◉ Live       │ [Last 24 h ▾] [Host ▾] [Severity ≥ ▾] [Facility ▾] [Search …      ]  │
│ ⌂ Hosts      │                                                                      │
│              │ TIME             HOST             SEV     TAG      MESSAGE           │
│              │ 21:00:03.120     tasmota-9FBF00   INFO    tasmota  MQT: tele/…       │
│              │ 21:00:02.884     nas              WARN    smartd   Device /dev/sda…  │
│              │ 21:00:01.002     router           ERR     kernel   eth0: link down   │
│              │ …                                                                    │
│ ──────────── │                                              [‹ Newer] [Older ›]     │
│ 2026.12.01.2 │                                                                      │
└──────────────┴──────────────────────────────────────────────────────────────────────┘
```

### 3.5 Repository Layout

The viewer lives in the `viewer/` folder of the `phylax-syslog-service` repository, so schema changes and viewer changes are made, reviewed and released together.

```
phylax-syslog-service/
├── src/                      # Node service (+ src/db/ for the database writer)
├── viewer/
│   ├── go.mod                # module github.com/noschvie/phylax-syslog-service/viewer
│   ├── cmd/phylax-syslog-viewer/main.go
│   ├── internal/
│   │   ├── config/           # environment configuration
│   │   ├── store/            # read-only SQLite queries, schema version check
│   │   ├── live/             # poller and SSE fan-out
│   │   ├── service/          # client for the service's /health and /metrics
│   │   ├── auth/             # Keycloak OIDC (from pmss-api-tester)
│   │   └── web/              # handlers, templ components, static assets
│   ├── Dockerfile
│   └── README.md
├── docs/
│   ├── design/viewer-design-v0.2.md  # this document
│   └── database.md                    # schema reference (phase 1)
└── .github/workflows/        # Node and Go jobs, one release for both images
```

Images:

| Image | Built from |
| --- | --- |
| `ghcr.io/noschvie/phylax-syslog-service` | repository root (unchanged) |
| `ghcr.io/noschvie/phylax-syslog-viewer` | `viewer/` |

The release workflow builds both images with the same version tag (e.g. `2026.12.15`). A viewer image therefore always matches the schema of the service image with the same tag.

### 3.6 Deployment

```yaml
services:
  phylax-syslog:
    image: ghcr.io/noschvie/phylax-syslog-service:${VERSION}
    user: "1000:1000"
    ports: ["514:514/udp"]
    environment:
      - SYSLOG_DB_ENABLED=true
      - SYSLOG_DB_PATH=/var/lib/phylax/syslog.db
      - TZ=Europe/Vienna             # log files and viewer show the same times
      - HEALTH_HOST=0.0.0.0          # reachable for the viewer inside the Compose network, not published
    volumes:
      - ./volumes/logs:/var/log/syslog
      - ./volumes/data:/var/lib/phylax

  phylax-syslog-viewer:
    image: ghcr.io/noschvie/phylax-syslog-viewer:${VERSION}
    user: "1000:1000"
    ports: ["8090:8090"]             # or only behind Nginx Proxy Manager
    environment:
      - DB_PATH=/var/lib/phylax/syslog.db
      - SYSLOG_SERVICE_URL=http://phylax-syslog:8091
      - TZ=Europe/Vienna             # same as the service
      - OIDC_ISSUER_URL=https://keycloak.example.org/realms/Tasmofleet
      - OIDC_CLIENT_ID=phylax-syslog-viewer
      - OIDC_CLIENT_SECRET=${OIDC_CLIENT_SECRET}
      - OIDC_CALLBACK_URL=https://syslog.example.org/auth/callback
    volumes:
      - ./volumes/data:/var/lib/phylax
    depends_on: [phylax-syslog]
```

The viewer image is a static Go binary on `distroless/static:nonroot`, cross-compiled for `linux/amd64` and `linux/arm64` like the PMSS API Tester. Expected footprint on a Raspberry Pi 5: image around 20 MB, memory below 50 MB.

## 4. Data Model

The service owns the schema and migrates it on start. The schema version is stored in `PRAGMA user_version`. The viewer checks it at start and on every request; with an unknown version it shows an error page instead of wrong data.

### 4.1 Table `messages`

| Column | Type | Content |
| --- | --- | --- |
| `id` | `INTEGER PRIMARY KEY` | Ascending, used for paging and the live view |
| `received_at` | `INTEGER NOT NULL` | Reception time, Unix milliseconds UTC |
| `timestamp` | `INTEGER NOT NULL` | Message timestamp (parsed or reception time), Unix milliseconds UTC |
| `sender` | `TEXT` | Sender IP address |
| `hostname` | `TEXT NOT NULL` | Parsed hostname |
| `facility` | `INTEGER` | 0–23 |
| `severity` | `INTEGER` | 0 (emergency) – 7 (debug) |
| `tag` | `TEXT` | Tag / APP-NAME |
| `message` | `TEXT NOT NULL` | Message text, unchanged (line breaks not escaped) |
| `format` | `TEXT NOT NULL` | `rfc5424`, `rfc3164`, `phylax`, `fallback` |
| `structured_data` | `TEXT` | Raw RFC 5424 STRUCTURED-DATA |

Indexes: `(received_at)`, `(hostname, received_at)`, `(severity, received_at)`.

Times are stored in UTC and shown in the time zone of the viewer container (section 5.6).

### 4.2 Full-text Search

An FTS5 table `messages_fts` with external content (`content='messages'`) indexes `message`, `tag` and `hostname`; insert and delete triggers keep it in sync. Tokenizer `unicode61` (words, case-insensitive): small index, simple behaviour.

The viewer builds the FTS query from the search field: every word is quoted and searched as a prefix, all words must match. `9FBF link` becomes `"9FBF"* AND "link"*` and finds `tasmota-9FBF00 … link down`. Raw FTS syntax from the browser is not accepted. Substrings inside a word (`FBF` in `9FBF00`) are not found; the host filter covers the most common case of searching by device name.

### 4.3 Table `hosts`

| Column | Content |
| --- | --- |
| `hostname` (primary key) | Parsed hostname |
| `sender` | Last sender address |
| `first_seen`, `last_seen` | Unix milliseconds UTC |
| `message_count` | Messages since the host was first seen (not reduced by retention) |
| `last_severity` | Severity of the last message |

The writer updates it once per batch with an upsert, so the host list needs no aggregation over `messages`.

### 4.4 Retention and Size

- `SYSLOG_DB_RETENTION_DAYS` (default 14) deletes messages by `received_at`, in batches of 5,000 rows per transaction, during the daily retention run of the service; then `PRAGMA incremental_vacuum` returns free pages.
- The database retention is independent of the file retention; the files are the long-term archive.
- Size estimate: about 400–500 bytes per message including indexes and FTS (`unicode61`). 100,000 messages per day result in roughly 45 MB per day, about 650 MB for 14 days. On a Raspberry Pi an SSD is recommended; a shorter retention reduces the size proportionally.

### 4.5 Metrics and Health of the Writer

New metrics of the service: rows written, write errors, batch duration, database size. The `/health` check `database` fails when the database cannot be written.

## 5. Functional Areas

### 5.1 Overview

- Status cards: service status (from `/health` of the service), messages in the last 24 h, active hosts, errors (severity ≤ 3) in the last 24 h, database size and oldest message.
- Messages per hour for the last 24 h as a bar chart, rendered server-side as SVG (no chart library).
- Most active hosts and hosts with the most errors in the last 24 h.

### 5.2 Messages

- Columns: time, host, severity (badge), facility, tag, message (mono, single line, truncated).
- Filters: time range (15 min, 1 h, 24 h, 7 d, custom), host (several), minimum severity, facility, tag, full-text search.
- Filters are part of the URL (`hx-push-url`): links can be shared, the browser's back button works.
- Paging by `id` (keyset: newer / older), 100 rows per page; no `OFFSET`, so paging stays fast on large tables.
- Every query has a time limit (5 s) and a maximum time range for full-text search.

### 5.3 Message Detail

- All stored fields, reception time and message time side by side with their difference, sender address, format, structured data.
- Multi-line messages shown with their line breaks.
- Context: the 25 messages of the same host before and after.

### 5.4 Live View

- New messages appear at the top as they arrive, with the filters host, minimum severity and text.
- Pause and resume; the page keeps at most 500 rows.
- Implementation: one poller per viewer process reads `WHERE id > last_id` every second and distributes new rows to all connected browsers via Server-Sent Events, each with its own filter. The number of database queries does not grow with the number of browsers.

### 5.5 Hosts

- Hostname, last sender address, first and last seen, message count, severity of the last message.
- Hosts without a message for longer than a configurable time are marked as quiet.
- Each row links to the message list filtered by the host.

### 5.6 Time Zone

All times are shown in the time zone of the viewer container, set with `TZ` (e.g. `Europe/Vienna`). The Compose file sets the same `TZ` for the service and the viewer, so the viewer shows exactly the times that are in the log files.

- Time-range filters ("last 24 h", "today", custom dates) use the same zone.
- The zone abbreviation (`CET` / `CEST`) is shown in the column header of times and in the page footer.
- Every displayed time carries the full UTC value in `<time datetime="…">` (tooltip, copy).
- The distroless image contains no time zone database. The binary embeds it with the Go package `time/tzdata` (about 450 KB), otherwise `TZ` would silently fall back to UTC. An unknown `TZ` stops the viewer at startup with an error.

## 6. Security and Privacy

- **Sign-in:** single sign-on with Keycloak as in the PMSS API Tester: realm `Tasmofleet`, confidential client `phylax-syslog-viewer`, authorization code flow, server-side session, CSRF protection for state-changing requests such as logout. The login theme of TasmoFleet applies. Sign-in is active when the `OIDC_*` variables are set; without them the viewer starts without sign-in and shows a permanent notice in the top bar (only for development or a trusted network).
- **Authorization:** the client role `syslog-viewer` of the client `phylax-syslog-viewer` grants read access. A signed-in user without it gets `403` with an explanation. The role is a client role, so the realm gets no additional global role.
- **Log contents are sensitive:** they can contain user names, IP addresses or secrets that applications logged. The viewer never writes message contents or search terms to its own log.
- **Output:** `templ` escapes all values. Security headers: a Content Security Policy without inline scripts and styles, `X-Content-Type-Options`, `Referrer-Policy`, `frame-ancestors 'none'`.
- **Database access:** read-only connection; the viewer has no code path that writes.

## 7. Configuration

### 7.1 Service (new variables)

| Variable | Default | Description |
| --- | --- | --- |
| `SYSLOG_DB_ENABLED` | `false` | Write the database in addition to the files |
| `SYSLOG_DB_PATH` | `/var/lib/phylax/syslog.db` | Database file |
| `SYSLOG_DB_FLUSH_INTERVAL` | `1000` | Milliseconds between database batches |
| `SYSLOG_DB_RETENTION_DAYS` | `14` | Delete messages older than this; `0` keeps everything |

### 7.2 Viewer

| Variable | Default | Description |
| --- | --- | --- |
| `HTTP_ADDR` | `:8090` | Listen address |
| `DB_PATH` | `/var/lib/phylax/syslog.db` | Database file (opened read-only) |
| `SYSLOG_SERVICE_URL` | – | Base URL of the service for `/health` and `/metrics`; without it the status cards show "not configured" |
| `LIVE_POLL_INTERVAL` | `1s` | Poll interval of the live view |
| `HOST_QUIET_AFTER` | `24h` | Mark hosts without messages for this long |
| `TZ` | `UTC` | Time zone for displayed times and time-range filters; set the same value as for the service |
| `OIDC_ISSUER_URL`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `OIDC_CALLBACK_URL`, `OIDC_COOKIE_SECURE` | – | Keycloak sign-in, same names and meaning as in the PMSS API Tester |
| `OIDC_REQUIRED_ROLE` | `syslog-viewer` | Client role required for access |

## 8. Test Concept

- **Service (Jest):** schema creation and migration, batched writes, behaviour on write errors, retention in batches, `hosts` upsert, FTS triggers.
- **Viewer (Go):** table-driven tests for filters, keyset paging, FTS query escaping and time ranges against temporary databases; handler tests with `httptest`; live poller and SSE fan-out; schema version check; the typography test from the PMSS API Tester.
- **Contract test:** in CI the Node service writes a fixture database with known messages; the Go tests read it. A schema change that breaks the viewer fails the build.
- **Browser tests (phase 4):** Playwright flows and visual regression baselines in light and dark theme, as in the PMSS API Tester.

## 9. Performance Targets (Raspberry Pi 5, SSD, 1 million messages)

| Operation | Target |
| --- | --- |
| Message list, first page, any single filter | < 200 ms |
| Full-text search over 24 h | < 500 ms |
| Live view latency (reception to browser) | ≤ 2 s |
| Database writer overhead in the service | no lost UDP messages at 1,000 messages/s |
| Viewer memory | < 50 MB |

## 10. Phases

- [ ] **Phase 1 – Database writer:** schema and migrations, writer in the service, database retention, metrics and health check, `docs/database.md`, contract fixture; verify `node:sqlite` and WAL access across containers. Release.
- [ ] **Phase 2 – Viewer skeleton:** `viewer/` Go module, layout and assets from the PMSS API Tester, overview and message list with filters and paging, Dockerfile, CI jobs, release of both images, Compose example.
- [ ] **Phase 3 – Detail, live view, hosts:** message detail with context, live view via SSE, host list.
- [ ] **Phase 4 – Security and polish:** Keycloak sign-in, security headers, Playwright flows and visual baselines, documentation.
- [ ] **Later:** CSV export of a filtered list, saved filters, per-host charts.

## 11. Decisions of Version 0.1

| Question | Decision |
| --- | --- |
| Sign-in | Single sign-on with Keycloak as in the PMSS API Tester |
| Role | Client role `syslog-viewer` |
| Full-text search | Simple: `unicode61` word index, words searched as prefixes |
| Database retention | 14 days |
| Displayed time zone | `TZ` of the container, same as the service (e.g. `Europe/Vienna`) |
| Name | Phylax Syslog Viewer, image `phylax-syslog-viewer`, folder `viewer/` |
| Port | 8090, inside the container and on the host |

## 12. Summary of Architectural Decisions

| Topic | Decision |
| --- | --- |
| Storage | SQLite in addition to the log files; files remain the archive |
| Interface between service and viewer | Shared SQLite database (WAL), schema as the contract, service is the only writer |
| Schema ownership | Service; version in `PRAGMA user_version`, checked by the viewer |
| Viewer technology | Go, `templ`, HTMX 2.x, `htmx-ext-sse`, server-side rendering |
| Look and feel | TasmoFleet design system as adopted by the PMSS API Tester |
| SQLite drivers | `node:sqlite` (service), `modernc.org/sqlite` (viewer) |
| Live view | Server-side poller, Server-Sent Events |
| Repository | `viewer/` folder in `phylax-syslog-service` |
| Images | Two images, built and released together with the same version tag |
| viewer image | Static binary on distroless, `nonroot`, multi-arch by cross-compilation |
| Sign-in | Keycloak OIDC as in the PMSS API Tester, realm `Tasmofleet`, client role `syslog-viewer` |
| Full-text search | FTS5 `unicode61`, prefix search per word |
| Times | Stored in UTC, shown in the container's `TZ` (time zone database embedded) |
| Port | 8090 |
| Scope | Read-only |
