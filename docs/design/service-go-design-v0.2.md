# Phylax Syslog Service in Go – Design Document

**Version:** 0.2
**Date:** 1 December 2026
**Status:** All decisions taken (section 11); basis for phase 0

**Changes from 0.1:** service and viewer stay separate Go modules after the switch (D1); `NODE_ENV` is renamed to `LOG_FORMAT` with the same function (D6), already in the Node.js service in phase 0, with `NODE_ENV` accepted as deprecated fallback until the switch; the proposals for D2 to D5 are accepted (own metrics registry, `go_*` runtime metrics, `slog` JSON service logs, preview tag `go-preview`).

---

## 1. Objective

Port the Phylax Syslog Service from Node.js to Go. For senders, operators and the Phylax Syslog Viewer, the result is the **same service**: same image name, same configuration, same files, same database, same endpoints. Only the implementation changes.

Objectives:

- One language and toolchain for the whole repository (the viewer is already Go).
- Far fewer third-party dependencies in the image and in development.
- A smaller image without a JavaScript runtime, and lower memory use (relevant on a Raspberry Pi).
- Receiving decoupled from parsing and writing, so bursts are absorbed better.

### 1.1 Scope Exclusions

The port is explicitly:

- not a redesign: no new features, no changed defaults, no changed file layout,
- not a merge of service and viewer into one process or one container (the split of the viewer design, section 3, stays),
- not a change of the database schema (the viewer depends on it, [database.md](../database.md)).

Improvements that come up during the port are noted and done afterwards as separate changes, so differences between the two implementations always mean a bug.

## 2. Motivation and Current State

| | Today (Node.js) |
| --- | --- |
| Source | 3,472 lines in `src/` (20 files) |
| Tests | 2,237 lines, 15 Jest suites, 144 tests; integration tests start the real process |
| Runtime dependencies | 5 direct (`archiver`, `dotenv`, `node-cron`, `pino`, `pino-pretty`), **75 packages** in the image |
| All dependencies | 415 packages, 93 MB `node_modules` |
| Image | `node:26-alpine` with `dumb-init`, `tzdata`, BusyBox `wget` for the health check |
| Database | `node:sqlite` (built into Node.js 26) |

The dependency count is the main cost: on 1 December 2026 alone, three transitive packages (`glob`, `minimatch`, `readdir-glob`) needed `overrides` because the direct dependencies did not allow fixed versions (CHANGELOG, Security). Go covers almost all of it with the standard library: `archive/zip`, `log/slog`, `net`, `net/http`, `time`; SQLite through `modernc.org/sqlite`, which the viewer already uses.

The service works and is not a bottleneck for the expected load (some 50 Tasmota devices and a few servers). The port is therefore a maintenance decision, not a fix. It is worth it only if it does not change behaviour; sections 3 and 8 are about making sure of that.

## 3. Compatibility Contract

Everything in this section must be **identical** between the Node.js and the Go implementation. Where Go cannot match exactly, the difference is listed in 3.12 and decided in section 11.

### 3.1 Configuration

All variables of [configuration.md](../configuration.md) with the same names, defaults, units (milliseconds, bytes, days) and validation rules; an invalid value stops the service with exit code 1 and a message naming the variable. `.env` in the working directory is read, and variables already set in the environment take precedence (as `dotenv` does today).

The only rename is `NODE_ENV` → `LOG_FORMAT` (D6, section 3.13). It happens in the Node.js service in phase 0, so both implementations start from the same variables.

### 3.2 Reception

- UDP on `0.0.0.0:SYSLOG_PORT`, IPv4, one datagram is one message.
- Receive and send buffer sizes from `SYSLOG_UDP_BUFFER_SIZE`; a warning when the kernel grants less (`rmem_max`), as today.
- UTF-8 decoding; invalid bytes are replaced, never dropped.

### 3.3 Parsing

The order and rules of [architecture.md](../architecture.md#message-parsing): RFC 5424, RFC 3164, Phylax ISO format, fallback. In detail:

- removal of trailing `\n`, `\r\n`, `\0`; line breaks inside the message are kept,
- RFC 5424 offsets, fractions of any length, NILVALUE handling, structured data with spaces and escapes, BOM removal,
- RFC 3164 year: the year that puts the time stamp closest to the reception time,
- the Phylax ISO format (`YYYY-MM-DD HH:mm:ss,fff`, comma and exactly three digits),
- fallback: raw message including `<PRI>`, sender address as hostname, reception time as time stamp.

### 3.4 Output Lines

Byte for byte the same lines for `standard` and `extended`: time stamp format `yyyy-MM-dd HH:mm:ss.fff` in the local time of `TZ`, field order, `[TAG]` omitted when empty, single spaces, rsyslog-style octal escaping of control characters (`#012`), tabs kept, one message per line, `\n` line ends, UTF-8 without BOM.

### 3.5 Files

- Names: `<host>.log`, `<host>.<YYYY-MM-DD>.log`, `<host>.<YYYY-MM-DD>.<n>.log`, `….log.zip`; hostname sanitizing (`a-z A-Z 0-9 . _ -`, everything else `_`); `_overflow.log`.
- Rotation with the first message after local midnight (old lines first into the old file), by size (`SYSLOG_FILE_SIZE_LIMIT` including buffered bytes), never empty files; adoption of an existing `<host>.log` after a restart, including the rotation under its last day.
- Flush every `SYSLOG_FLUSH_INTERVAL`; failed writes are retried with the next flush, at most 100,000 lines kept per logger.
- ZIP archives with one entry under the base name, deflate level 9, the `.log` deleted only after success; one compression at a time.
- Retention by the date in the file name, at start-up and daily at 00:30 local time, `0` disables it, the active file is never touched.
- Logger limit, overflow file, idle release after `SYSLOG_LOGGER_IDLE_TIMEOUT` with the same rules.
- File permissions as today (files 0644, directories 0755, owner = container user).

### 3.6 Database

The schema, `application_id` (`0x50484C58`), `user_version`, WAL mode, `auto_vacuum` set before WAL, FTS5 table and triggers, the `hosts` table, batch writing every `SYSLOG_DB_FLUSH_INTERVAL`, retention after `SYSLOG_DB_RETENTION_DAYS`, the WAL checkpoint on shutdown, and the refusal to touch a foreign database. The schema SQL is moved, not rewritten: the Go writer runs the same statements as `src/db/schema.js`.

The contract fixture (`npm run fixture:db`, used by the viewer tests) is generated by the Go writer from phase 3 on, with the same 14 messages.

### 3.7 Health

`GET /health` on `HEALTH_HOST:HEALTH_PORT`: the same JSON fields (`status`, `version`, `uptimeSeconds`, `checks`), the same checks (`udp`, `storage`, `flush`, `compression`, `retention`, `loggers`, `database`) with the same thresholds, `503` only on `fail`. Message texts may differ in wording; tools must only rely on `status`.

### 3.8 Metrics

`GET /metrics` in Prometheus text format: every `phylax_syslog_*` metric of [monitoring.md](../monitoring.md) with the same name, type, labels, unit and meaning, including `process_start_time_seconds` and `process_resident_memory_bytes`. New metrics may be added (see 4.3); the Node.js-specific ones are replaced (3.12).

### 3.9 Heartbeat

`HEARTBEAT|<counter>|<ISO 8601 UTC time>|phylax-syslog-service` via UDP at `HEARTBEAT_INTERVAL`, same counter semantics.

### 3.10 Start-up and Shutdown

The order of [architecture.md](../architecture.md#startup-and-shutdown); on `SIGTERM`/`SIGINT`: stop receiving, flush all loggers, write the last database batch and checkpoint, wait up to 60 s for a running compression; exit codes as listed there (0 on signals, 1 on errors). Shutdown runs once.

### 3.11 Image and Deployment

Image `ghcr.io/noschvie/phylax-syslog-service` with the same tags; ports `514/udp` and `8080/tcp`; volumes `/var/log/syslog` and `/var/lib/phylax`; user `1000:1000` by default; built-in health check; `linux/amd64` and `linux/arm64`. Both Compose files keep working without changes.

### 3.12 Deliberate Differences

| Area | Node.js | Go | Reason |
| --- | --- | --- | --- |
| Runtime metrics | `nodejs_heap_used_bytes`, `nodejs_eventloop_delay_p99_seconds` | `go_memstats_heap_inuse_bytes`, `go_goroutines` | No event loop; equivalent load indicators |
| `phylax_syslog_build_info` labels | `version`, `nodejs` | `version`, `go` | Runtime version |
| Service logs (stdout) | pino JSON, numeric levels (`"level":30`) | `log/slog` JSON, text levels (`"level":"INFO"`) | Standard library; see decision D4 |
| `NODE_ENV` | `development` = human-readable logs | renamed to `LOG_FORMAT` (3.13) | Name tied to Node.js; renamed in both implementations |
| Health check in the image | BusyBox `wget` | `phylax-syslog-service healthcheck` | No shell in a distroless image (as in the viewer) |

Dashboards or alerts that use the Node.js runtime metrics have to be adapted; nothing else should notice the switch.

### 3.13 `LOG_FORMAT` instead of `NODE_ENV`

`NODE_ENV` only switches the format of the service's own logs (`src/utils/logger.js`); its name refers to Node.js and means nothing to a Go binary. The switch and its function stay, under a new name next to `LOG_LEVEL`:

| `LOG_FORMAT` | Service logs on stdout |
| --- | --- |
| `json` (default) | One JSON object per line (for `docker compose logs`, log collectors) |
| `text` | Human-readable lines (today `pino-pretty`, in Go the `slog` text handler) |

- Any other value stops the service with exit code 1. The error message points out that the format of the **log files** is `SYSLOG_LOG_FORMAT` (`standard`/`extended`), since the two names are close.
- **Transition:** introduced in the Node.js service in phase 0. If `LOG_FORMAT` is not set, `NODE_ENV=development` still selects `text` and logs a deprecation warning; the Go service accepts the same fallback. Compose files, `.env.example` and [configuration.md](../configuration.md) switch to `LOG_FORMAT` in phase 0 (`docker-compose_dev.yml`: `text`, `docker-compose.yml`: `json`).
- The fallback is removed with the switch in phase 5 and listed in the CHANGELOG.

## 4. Architecture

### 4.1 Overview

```mermaid
flowchart LR
    Sender["Syslog senders"] -- "UDP :514" --> Receiver
    subgraph Process["Go process"]
        Receiver["receiver<br/>goroutine: read socket"] -- "channel<br/>(bounded)" --> Dispatcher
        Dispatcher["dispatcher<br/>parse, route, buffer"] -- "flush tick:<br/>swapped buffers" --> Writer["writer<br/>append, rotate"]
        Writer -- "rotated file" --> Zipper["zipper<br/>one worker"]
        Dispatcher -- "optional" --> DbWriter["db writer<br/>batch every 1 s"]
        Retention["retention<br/>daily 00:30"]
        HTTP["HTTP :8080<br/>/health, /metrics"]
        Heartbeat["heartbeat (optional)"]
    end
    Writer --> Files[("host.log")]
    Zipper --> Archives[("host.date.log.zip")]
    DbWriter --> Db[("syslog.db")]
```

- **receiver**: one goroutine that does nothing but read datagrams (with reception time and sender address) and put them into a bounded channel. It never waits for the disk. If the channel is full, the datagram is counted as dropped (new metric, 4.3) instead of blocking the socket, so drops show up in our own metrics, not only in the kernel's.
- **dispatcher**: one goroutine that owns all logger state (no locks): parses, formats the line, routes to the logger of the host, applies the limit and idle release, hands messages to the database writer. On every flush tick it swaps the buffers out and passes them to the writer, as today.
- **writer**: writes the swapped buffers file by file in order and rotates; per host the order of lines is the order of reception. Failed writes go back to the dispatcher and are retried with the next flush.
- **zipper**: one worker with a queue, like `WorkQueue` + `LogZipper` today.
- **db writer**, **retention**, **heartbeat**, **HTTP**: own goroutines; state for health and metrics is read through small, lock-protected snapshots.

Shutdown uses one `context.Context` that is cancelled on the signal; the components stop in the order of 3.10, each with its own wait.

### 4.2 Mapping of the Components

| Node.js | Go package | Notes |
| --- | --- | --- |
| `src/index.js` | `cmd/phylax-syslog-service` | Start-up order, signals, `version` and `healthcheck` subcommands |
| `src/utils/env.js`, `src/config.js` | `internal/config` | Own `.env` reader (a few lines, no dependency), same validation |
| `src/utils/logger.js` | `internal/logging` | `log/slog`; `LOG_FORMAT`: JSON or text handler (3.13) |
| `src/syslog/syslogService.js`, `udpStats.js` | `internal/receiver` | `net.ListenUDP`, `SetReadBuffer`/`SetWriteBuffer`, `/proc/net/udp` statistics |
| `src/syslog/syslogMessage.js` | `internal/message` | Parser and line formatter; pure functions, table-driven tests |
| `src/syslog/syslogManager.js`, `syslogLogger.js` | `internal/files` | Dispatcher state, writer, rotation, limit, overflow |
| `src/syslog/logZipper.js`, `utils/workQueue.js` | `internal/files` (zipper) | `archive/zip`, `compress/flate` level 9 |
| `src/syslog/logRetention.js` (node-cron) | `internal/files` (retention) | Next 00:30 computed with `time`, no cron library |
| `src/db/schema.js`, `databaseWriter.js` | `internal/db` | `modernc.org/sqlite`, same SQL, prepared statements, one transaction per batch |
| `src/health.js` | `internal/health` | Same checks and thresholds |
| `src/metrics.js`, `utils/metricsRegistry.js` | `internal/metrics` | Own small registry (D2), same exposition format |
| `src/httpServer.js` | `internal/httpapi` | `net/http`, timeouts |
| `src/heartbeat/heartbeatSender.js` | `internal/heartbeat` | — |

### 4.3 Additions

Only what the new structure needs to be observable:

- `phylax_syslog_receive_queue_length` (gauge) and `phylax_syslog_receive_queue_drops_total` (counter): fill level of the channel between receiver and dispatcher, and datagrams dropped because it was full.
- `go_memstats_heap_inuse_bytes`, `go_goroutines` (3.12).

### 4.4 Dependencies

| | Node.js | Go |
| --- | --- | --- |
| ZIP | `archiver` (+ ~60 transitive packages) | `archive/zip` |
| Service logs | `pino`, `pino-pretty` | `log/slog` |
| `.env` | `dotenv` | own reader |
| Schedule | `node-cron` | `time` |
| SQLite | built in (`node:sqlite`) | `modernc.org/sqlite` (as the viewer) |

The Go module of the service needs **one** direct dependency. It is checked like the viewer's: `go mod tidy -diff`, Dependabot for `go_modules`, `govulncheck` in CI.

### 4.5 Repository Layout During the Port

```
phylax-syslog-service/
├── src/, test/, package.json   # Node.js implementation (until phase 5)
├── service/                    # Go implementation (new module)
│   ├── cmd/phylax-syslog-service/
│   ├── internal/…
│   ├── Dockerfile
│   └── go.mod
├── viewer/                     # unchanged
└── test/contract/              # contract tests and golden corpus (section 8), used by both
```

After the switch (phase 5), `src/` and the Node.js tooling are removed. `service/` and `viewer/` **stay separate Go modules** (D1): each has its own `go.mod`, dependencies, Dockerfile, CI job and Dependabot entry, and they can be updated and released independently of each other's dependencies (the viewer brings templ, OIDC and JOSE, the service needs none of them). The database schema stays the contract between them as today: the service owns it, the viewer checks `application_id` and `user_version` and is tested against the contract fixture written by the service (section 3.6). No Go code is shared between the modules.

### 4.6 Image

Multi-stage build as for the viewer: cross-compiling build stage (`CGO_ENABLED=0`, `-trimpath`, version via `-ldflags`), runtime `gcr.io/distroless/static-debian13`, `time/tzdata` embedded (`TZ` works without a tzdata package), `USER 1000:1000`, the directories `/var/log/syslog` and `/var/lib/phylax` created in the build stage and copied with owner 1000, `HEALTHCHECK` with the `healthcheck` subcommand. Binding UDP port 514 as non-root works as today (Docker allows unprivileged ports inside the container network namespace).

Image size and memory use are measured in phase 4 against the Node.js image on the same host and written into this document; they are expected, not promised, to be clearly smaller.

## 5. Concurrency and Ordering

- Per host, lines are written in the order of reception (one dispatcher, writer processes the swapped buffers in order).
- Between hosts no order is guaranteed, as today.
- The database writer receives messages in reception order; its batch is one transaction.
- Rotation of one host happens between two writes of that host only, never in the middle of a buffer.
- No component blocks the receiver; back-pressure ends at the bounded channel and becomes a counted drop.

## 6. Time Handling

All local times (file dates, midnight rotation, 00:30 retention, output time stamps) use the zone of `TZ`, loaded from the embedded tzdata. Tests cover the change to and from daylight saving time in `Europe/Vienna` (a day with 23 and one with 25 hours) for midnight rotation, retention dates and output time stamps; the Node.js implementation is checked against the same cases first, so both behave the same on those days.

## 7. Security

- The image contains only the binary and tzdata: no shell, no package manager, no JavaScript runtime.
- Runs as user 1000, read-only root file system possible (only the two volumes are written); documented as an option for the Compose files.
- Hostnames from the network stay untrusted: same sanitizing for file names, same logger limit.
- `govulncheck` and Dependabot for the Go module; the `overrides` in `package.json` disappear with the Node.js code.

## 8. Test Concept

The port is only as good as the evidence that nothing changed. Three layers:

### 8.1 Golden Corpus (Parser and Output Lines)

`test/contract/corpus/` holds raw datagrams (as received, including control characters, invalid UTF-8, multi-line messages, every format and many edge cases from the existing parser tests and from real traffic) and, per datagram, the expected output line in `standard` and `extended` format and the expected parsed fields as JSON. The expected files are **generated from the Node.js implementation** in phase 0, reviewed, and committed. Fixed reception time and `TZ` make them reproducible.

Both implementations get a small test entry point that turns corpus input into lines and fields; CI compares both byte for byte with the committed files.

### 8.2 Black-box Contract Tests (Process)

The existing integration, monitoring and shutdown suites already start the real process (`test/helpers/service.js`) and talk to it over UDP and HTTP. The helper gets a variable `PHYLAX_SERVICE_COMMAND`; CI runs these suites in a matrix against the Node.js process and the Go binary. They are extended to the whole contract of section 3: file names and rotation (with a fake clock: a test-only variable `PHYLAX_TEST_NOW_OFFSET`, accepted by both implementations), size rotation, ZIP contents, retention, overflow, database contents, health JSON, metric names and types, heartbeat payload, exit codes.

### 8.3 Unit Tests in Go

Table-driven tests per package, ported from the Jest suites (`syslogMessage` 34 tests, `syslogLogger`, `syslogManager`, `logRetention`, `databaseWriter`, `health`, `metricsRegistry`, `udpStats`, `config`), all with `-race`.

### 8.4 Replay on Real Traffic

Before the switch: 24 hours of real traffic of hadersdorf are recorded (`tcpdump -i any -w syslog.pcap udp port 514`) and replayed in order and with the original gaps (a small Go tool in `service/tools/replay`) into both implementations side by side. The resulting log files are compared with `diff` (in `standard` format, where the reception time does not appear); the databases are compared row by row except for reception times. Any difference is a bug or has to be listed in 3.12.

### 8.5 Load

The burst test of the UDP buffer fix (5,000 messages as fast as possible) is repeated for both; the Go service must not receive fewer messages than the Node.js service with the same `SYSLOG_UDP_BUFFER_SIZE`.

## 9. Phases

| Phase | Content | Done when |
| --- | --- | --- |
| 0 | Golden corpus generated from Node.js; `PHYLAX_SERVICE_COMMAND` and test clock in the contract tests; contract tests extended to all of section 3; `LOG_FORMAT` in the Node.js service, Compose files and docs (3.13) | All contract tests green against Node.js; useful on its own, even without the port |
| 1 | Go skeleton in `service/`: config and `.env`, logging, receiver, parser and formatter, `/health` and `/metrics` skeleton, image, CI job | Golden corpus green for Go |
| 2 | Files: dispatcher, writer, rotation, limit and overflow, ZIP, retention, shutdown | Process contract tests of files and shutdown green against Go |
| 3 | Database writer, heartbeat, UDP statistics, all health checks and metrics; fixture generated by Go | Whole contract matrix green; viewer tests green with the Go fixture |
| 4 | Preview image (D5), replay on hadersdorf, load test, measurements of size and memory into this document, docs | Replay without unexplained differences |
| 5 | Switch: `phylax-syslog-service` built from `service/`, Node.js code, `package.json` and Jest removed, `NODE_ENV` fallback removed, docs and CHANGELOG; release | Release published; one release later the corpus generator for Node.js is removed |

Every phase is a pull request (or a few) of its own and can stop there: phase 0 improves the tests of the current service even if the port is not continued.

## 10. Risks

| Risk | Mitigation |
| --- | --- |
| Small parser or formatting differences (dates, escapes, Unicode) | Golden corpus byte for byte, replay of real traffic |
| Daylight saving time and midnight edge cases | Tests with fake clock in both implementations (section 6) |
| Rotation and file states after crashes or restarts | Contract tests that kill the process (`SIGKILL`) and restart it on the same directory |
| SQLite behaviour (locking with the viewer, WAL) | Same SQL, same pragmas; viewer tests and e2e tests against the Go fixture and a Go-written database |
| `arm64` (Raspberry Pi) | Cross-compiled in CI like the viewer; replay and load test on the real host |
| Effort larger than expected | Phases are independent; phase 0 is valuable alone; switch only after phase 4 |

## 11. Decisions

| # | Question | Decision | Status |
| --- | --- | --- | --- |
| D1 | Layout after the switch: two Go modules (`service/`, `viewer/`) or one module at the root | **Two separate modules, also after the switch** (4.5) | decided |
| D2 | Metrics: own small registry (port of `metricsRegistry.js`) or `prometheus/client_golang` | **Own registry**: exact control of the output, no further dependencies | decided |
| D3 | Node.js runtime metrics: replace with `go_*` (3.12) | **Yes**; listed in CHANGELOG and monitoring.md | decided |
| D4 | Service log format: `slog` JSON with text levels instead of pino's numeric levels | **Yes**; nobody parses the service's own logs today (Uptime Kuma uses `/health`) | decided |
| D5 | Preview in phase 4: separate tag (`go-preview`) of the same image, or a separate image name | **Tag `go-preview` of `phylax-syslog-service`, never `latest`** | decided |
| D6 | `NODE_ENV` as switch for human-readable logs | **Keep the switch and its function, rename it to `LOG_FORMAT`** (`json`/`text`), in the Node.js service already in phase 0, `NODE_ENV` as deprecated fallback until phase 5 (3.13) | decided |

## 12. Summary

The port keeps the service identical from the outside (section 3, with `LOG_FORMAT` as the only renamed variable) and replaces the implementation underneath with Go: one dependency instead of 75 packages in the image, a distroless image like the viewer, and a receiver that no longer waits for the disk. A golden corpus generated from today's service, black-box contract tests run against both implementations, and a replay of real traffic make differences visible before the switch. The work is split into phases that can each stop on their own; phase 0 improves the tests of the current service regardless of the decision to port.
