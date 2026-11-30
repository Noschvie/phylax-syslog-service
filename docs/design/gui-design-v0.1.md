# Phylax Syslog GUI – Design Document

**Version:** 0.1 (draft)
**Date:** 30 November 2026
**Status:** Draft for review; open decisions in section 11

---

## 1. Objective

The Phylax Syslog GUI is a read-only web interface for the messages received by the Phylax Syslog Service.

Objectives:

- Find messages quickly: filter by time, host, severity, facility and tag, full-text search.
- Follow incoming messages live.
- Show which hosts send messages and which have gone quiet.
- Show the state of the service (health, throughput, errors) at a glance.

The log files written by the service remain the primary archive. The GUI works on a SQLite database that the service writes in addition to the files.

### 1.1 Scope Exclusions

The GUI is explicitly:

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
- optional sign-in with Keycloak,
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
 Browser ◀── HTTP ── │ phylax-syslog-gui (Go)       │ ── GET /health, /metrics ──▶ service
                     │  templ + HTMX, SSE           │      (internal Compose network)
                     └──────────────────────────────┘
```

| Component | Responsibility |
| --- | --- |
| `phylax-syslog-service` | Receives and parses messages, writes files (as today) and **additionally** the database. Owns the schema, migrations and the database retention. |
| `phylax-syslog-gui` | Reads the database, renders the pages, streams new messages to the browser, shows the service health. Never writes to the database. |

### 3.2 Database as the Contract

The two containers share the SQLite database file; the schema is the interface between them (section 4).

Alternative considered: the service exposes a REST API and WebSocket, the GUI only calls it.

| | Shared database (chosen) | REST API in the service |
| --- | --- | --- |
| Code in the Node service | Writer only | Writer, query API, filters, paging, auth, WebSocket |
| Coupling | Schema | API contract plus availability: the GUI fails when the service restarts |
| Query flexibility | Full SQL in the GUI | Every filter needs an API change |
| Load on the receiver | Queries run in the GUI process | Queries run in the process that must not miss UDP packets |
| Constraint | Both containers on the same host and local file system | none |

The decisive points: the receiver stays small and is not slowed down by searches, and the GUI can evolve without changing the service. The constraint is acceptable for the intended single-host deployment.

### 3.3 SQLite Usage

- **Journal mode WAL:** one writer and any number of readers at the same time; readers never block the writer.
- **Single writer:** only the service writes. It batches inserts in one transaction per flush.
- **Write interval:** separate from the file flush, default 1 s (`SYSLOG_DB_FLUSH_INTERVAL`), so the live view is at most about 2 s behind.
- **Pragmas (writer):** `journal_mode=WAL`, `synchronous=NORMAL`, `busy_timeout=5000`, `auto_vacuum=INCREMENTAL` (set at creation), `foreign_keys=ON`.
- **Reader:** opens the file with `mode=ro` and `busy_timeout`. WAL readers need access to the `-shm` file, so both containers run as the same UID (1000) and the GUI mounts the volume read-write while opening the database read-only. To be verified in phase 1.
- **Storage:** local file system only. SQLite locking does not work reliably on NFS or SMB shares.
- **Drivers:**
  - Node: the built-in `node:sqlite` module (Node 26), no native dependency. To be verified in phase 1; fallback `better-sqlite3`.
  - Go: `modernc.org/sqlite` (pure Go). It keeps `CGO_ENABLED=0`, the static binary and the distroless image of the product family.

### 3.4 Product Family and UI

The GUI follows the look and feel of TasmoFleet and the PMSS API Tester and appears as another module of the same product family. It adopts from the PMSS API Tester:

- technology: Go, `templ` for HTML components, HTMX 2.x, `htmx-ext-sse` for the live view, no JavaScript build chain,
- `app.css` with the design tokens of the TasmoFleet design system (colours, radius, shadow, type tokens `--fs-*`), light and dark theme via `data-theme`,
- self-hosted Geist and Geist Mono fonts,
- layout: fixed sidebar (brand mark, navigation caption, navigation, version label), top bar (breadcrumbs, user, sign-in/out, theme toggle), page heading with eyebrow, title and subtitle, status cards,
- the typography rules and their enforcement test (`gui-typography.md`, `typography_test.go`): font sizes only from tokens, weights 400/500/600, no inline styles,
- the Keycloak integration of `internal/auth` (section 6).

The shared files are copied into `gui/` with a note of their origin (repository and commit). Extracting them into a shared module is a later option once a third module exists.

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

The GUI lives in the `gui/` folder of the `phylax-syslog-service` repository, so schema changes and GUI changes are made, reviewed and released together.

```
phylax-syslog-service/
├── src/                      # Node service (+ src/db/ for the database writer)
├── gui/
│   ├── go.mod                # module github.com/noschvie/phylax-syslog-service/gui
│   ├── cmd/phylax-syslog-gui/main.go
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
│   ├── design/gui-design-v0.1.md     # this document
│   └── database.md                    # schema reference (phase 1)
└── .github/workflows/        # Node and Go jobs, one release for both images
```

Images:

| Image | Built from |
| --- | --- |
| `ghcr.io/noschvie/phylax-syslog-service` | repository root (unchanged) |
| `ghcr.io/noschvie/phylax-syslog-gui` | `gui/` |

The release workflow builds both images with the same version tag (e.g. `2026.12.15`). A GUI image therefore always matches the schema of the service image with the same tag.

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
      - HEALTH_HOST=0.0.0.0          # reachable for the GUI inside the Compose network, not published
    volumes:
      - ./volumes/logs:/var/log/syslog
      - ./volumes/data:/var/lib/phylax

  phylax-syslog-gui:
    image: ghcr.io/noschvie/phylax-syslog-gui:${VERSION}
    user: "1000:1000"
    ports: ["127.0.0.1:8081:8080"]   # or behind Nginx Proxy Manager
    environment:
      - DB_PATH=/var/lib/phylax/syslog.db
      - SYSLOG_SERVICE_URL=http://phylax-syslog:8080
    volumes:
      - ./volumes/data:/var/lib/phylax
    depends_on: [phylax-syslog]
```

The GUI image is a static Go binary on `distroless/static:nonroot`, cross-compiled for `linux/amd64` and `linux/arm64` like the PMSS API Tester. Expected footprint on a Raspberry Pi 5: image around 20 MB, memory below 50 MB.

## 4. Data Model

The service owns the schema and migrates it on start. The schema version is stored in `PRAGMA user_version`. The GUI checks it at start and on every request; with an unknown version it shows an error page instead of wrong data.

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

Times are stored in UTC and converted for display (section 11).

### 4.2 Full-text Search

An FTS5 table `messages_fts` with external content (`content='messages'`) indexes `message`, `tag` and `hostname`; insert and delete triggers keep it in sync. The GUI builds FTS queries from the search field and escapes them (no raw FTS syntax from the browser in version 1).

Tokenizer: `unicode61` (words) or `trigram` (substrings such as parts of IP or MAC addresses, about three times the index size) – see section 11.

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
- Implementation: one poller per GUI process reads `WHERE id > last_id` every second and distributes new rows to all connected browsers via Server-Sent Events, each with its own filter. The number of database queries does not grow with the number of browsers.

### 5.5 Hosts

- Hostname, last sender address, first and last seen, message count, severity of the last message.
- Hosts without a message for longer than a configurable time are marked as quiet.
- Each row links to the message list filtered by the host.

## 6. Security and Privacy

- **Sign-in:** optional, as in the PMSS API Tester: if the `OIDC_*` variables are set, every page requires a Keycloak sign-in (realm `Tasmofleet`, authorization code flow, server-side session, CSRF protection for state-changing requests such as logout). Without them the GUI runs without sign-in and shows a notice; this is only acceptable in a trusted network.
- **Authorization:** version 1 grants read access to every signed-in user of the client. A realm or client role (e.g. `syslog-viewer`) is an open decision.
- **Log contents are sensitive:** they can contain user names, IP addresses or secrets that applications logged. The GUI never writes message contents or search terms to its own log.
- **Output:** `templ` escapes all values. Security headers: a Content Security Policy without inline scripts and styles, `X-Content-Type-Options`, `Referrer-Policy`, `frame-ancestors 'none'`.
- **Database access:** read-only connection; the GUI has no code path that writes.

## 7. Configuration

### 7.1 Service (new variables)

| Variable | Default | Description |
| --- | --- | --- |
| `SYSLOG_DB_ENABLED` | `false` | Write the database in addition to the files |
| `SYSLOG_DB_PATH` | `/var/lib/phylax/syslog.db` | Database file |
| `SYSLOG_DB_FLUSH_INTERVAL` | `1000` | Milliseconds between database batches |
| `SYSLOG_DB_RETENTION_DAYS` | `14` | Delete messages older than this; `0` keeps everything |

### 7.2 GUI

| Variable | Default | Description |
| --- | --- | --- |
| `HTTP_ADDR` | `:8080` | Listen address |
| `DB_PATH` | `/var/lib/phylax/syslog.db` | Database file (opened read-only) |
| `SYSLOG_SERVICE_URL` | – | Base URL of the service for `/health` and `/metrics`; without it the status cards show "not configured" |
| `LIVE_POLL_INTERVAL` | `1s` | Poll interval of the live view |
| `HOST_QUIET_AFTER` | `24h` | Mark hosts without messages for this long |
| `TZ` | `UTC` | Time zone for displayed times |
| `OIDC_ISSUER_URL`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `OIDC_CALLBACK_URL`, `OIDC_COOKIE_SECURE` | – | Keycloak sign-in, same names and meaning as in the PMSS API Tester |

## 8. Test Concept

- **Service (Jest):** schema creation and migration, batched writes, behaviour on write errors, retention in batches, `hosts` upsert, FTS triggers.
- **GUI (Go):** table-driven tests for filters, keyset paging, FTS query escaping and time ranges against temporary databases; handler tests with `httptest`; live poller and SSE fan-out; schema version check; the typography test from the PMSS API Tester.
- **Contract test:** in CI the Node service writes a fixture database with known messages; the Go tests read it. A schema change that breaks the GUI fails the build.
- **Browser tests (phase 4):** Playwright flows and visual regression baselines in light and dark theme, as in the PMSS API Tester.

## 9. Performance Targets (Raspberry Pi 5, SSD, 1 million messages)

| Operation | Target |
| --- | --- |
| Message list, first page, any single filter | < 200 ms |
| Full-text search over 24 h | < 500 ms |
| Live view latency (reception to browser) | ≤ 2 s |
| Database writer overhead in the service | no lost UDP messages at 1,000 messages/s |
| GUI memory | < 50 MB |

## 10. Phases

- [ ] **Phase 1 – Database writer:** schema and migrations, writer in the service, database retention, metrics and health check, `docs/database.md`, contract fixture; verify `node:sqlite` and WAL access across containers. Release.
- [ ] **Phase 2 – GUI skeleton:** `gui/` Go module, layout and assets from the PMSS API Tester, overview and message list with filters and paging, Dockerfile, CI jobs, release of both images, Compose example.
- [ ] **Phase 3 – Detail, live view, hosts:** message detail with context, live view via SSE, host list.
- [ ] **Phase 4 – Security and polish:** Keycloak sign-in, security headers, Playwright flows and visual baselines, documentation.
- [ ] **Later:** CSV export of a filtered list, saved filters, per-host charts.

## 11. Open Decisions

- [ ] **Sign-in in version 1:** optional as described in section 6, or mandatory?
- [ ] **Role check:** any signed-in user of the client, or a dedicated role such as `syslog-viewer`?
- [ ] **Full-text tokenizer:** `unicode61` (smaller, word search) or `trigram` (substring search, about three times the index)?
- [ ] **Database retention default:** 14 days?
- [ ] **Displayed time zone:** `TZ` of the GUI container for everyone, or the browser's time zone?
- [ ] **Image name:** `phylax-syslog-gui`?
- [ ] **Host port of the GUI** in the Compose example: `8081`, or only behind Nginx Proxy Manager?

## 12. Summary of Architectural Decisions

| Topic | Decision |
| --- | --- |
| Storage | SQLite in addition to the log files; files remain the archive |
| Interface between service and GUI | Shared SQLite database (WAL), schema as the contract, service is the only writer |
| Schema ownership | Service; version in `PRAGMA user_version`, checked by the GUI |
| GUI technology | Go, `templ`, HTMX 2.x, `htmx-ext-sse`, server-side rendering |
| Look and feel | TasmoFleet design system as adopted by the PMSS API Tester |
| SQLite drivers | `node:sqlite` (service), `modernc.org/sqlite` (GUI) |
| Live view | Server-side poller, Server-Sent Events |
| Repository | `gui/` folder in `phylax-syslog-service` |
| Images | Two images, built and released together with the same version tag |
| GUI image | Static binary on distroless, `nonroot`, multi-arch by cross-compilation |
| Sign-in | Keycloak OIDC as in the PMSS API Tester, realm `Tasmofleet` |
| Scope | Read-only |
