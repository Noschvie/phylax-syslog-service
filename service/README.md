# Phylax Syslog Service

UDP syslog receiver written in Go. Listens for syslog messages (RFC 5424, RFC 3164, Phylax ISO format), writes them into log files per host, rotates by time and size, compresses to ZIP, and optionally stores in SQLite for the web GUI.

Design: [../docs/design/service-go-design-v0.2.md](../docs/design/service-go-design-v0.2.md). Architecture: [../docs/architecture.md](../docs/architecture.md).

## Run

Recommended: Docker. Pre-built images from GHCR:

```bash
# in the repository root:
cp .env.example .env
# edit .env: TZ, SYSLOG_PORT (514 needs root outside a container), enable database if needed
mkdir -p volumes/logs

docker compose up -d
docker compose ps        # becomes "healthy" after ~10 s

# send a test message:
echo "<14>Nov 30 21:00:00 testhost MyApp: Hello World" | nc -u -w1 127.0.0.1 514
cat volumes/logs/testhost.log
```

See [../docs/deployment.md](../docs/deployment.md) for image tags, production setup, and troubleshooting.

For local development without Docker: [../docs/development.md](../docs/development.md#local-setup).

## Configuration

All configuration through environment variables; `service/.env` is loaded automatically. See [../docs/configuration.md](../docs/configuration.md) for all variables and their defaults.

| Variable | Default | Description |
| --- | --- | --- |
| `SYSLOG_PORT` | `514` | UDP port to listen on |
| `SYSLOG_LOG_DIR` | `/var/log/phylax` | Directory for log files per host |
| `SYSLOG_FLUSH_INTERVAL` | `5s` | Flush buffered writes (Go duration) |
| `SYSLOG_ROTATE_SIZE` | `100M` | Rotate file when it reaches this size |
| `SYSLOG_ROTATE_DAILY` | `true` | Rotate files daily at midnight |
| `SYSLOG_RETENTION_DAYS` | `30` | Delete files after this many days |
| `SYSLOG_DB_ENABLED` | `false` | Write all messages to SQLite (optional) |
| `SYSLOG_DB_RETENTION_DAYS` | `14` | Delete messages from the database after this many days |
| `SYSLOG_STATS_RETENTION_DAYS` | `400` | Delete hourly message counts (`message_stats_history`) after this many days, independent of the messages |
| `LOG_FORMAT` | `json` | Log format: `json` (production) or `text` (development) |
| `LOG_LEVEL` | `info` | Log level: `debug`, `info`, `warn`, `error` |
| `SERVICE_LOG_FILE` | empty | Service logs also to this file (rotated by size, compressed); `SERVICE_LOG_MAX_SIZE`, `SERVICE_LOG_MAX_BACKUPS`, `SERVICE_LOG_MAX_AGE` |
| `TZ` | `UTC` | Time zone for daily rotation and display |

The service reads `.env` from its working directory; environment variables win.

## Endpoints

| Path | Description |
| --- | --- |
| `GET /health` | Detailed health checks (JSON), 200 or 503; for Docker health check and Uptime Kuma |
| `GET /metrics` | Prometheus metrics: messages, errors, bytes, files, database writes |
| `GET /api/settings` | Effective retention settings (JSON); no token required |
| `POST /health/heartbeat` | UDP heartbeat endpoint (optional, see configuration) |
| `DELETE /api/hosts/{host}/messages` | *Delete messages* of a host (see below); needs `SERVICE_API_TOKEN` |
| `DELETE /api/hosts/{host}` | *Remove host* (see below); needs `SERVICE_API_TOKEN` |
| `GET /api/hosts/{host}/deletion` | Latest deletion job and progress; needs `SERVICE_API_TOKEN` |
| `GET /api/deletions` | Retained deletion jobs keyed by hostname; optional `state=running`; needs `SERVICE_API_TOKEN` |

### Retention settings

`GET /api/settings` returns the validated retention values in days, for example
`{"dbRetentionDays":14,"statsRetentionDays":400,"logRetentionDays":30}`.
They correspond to `SYSLOG_DB_RETENTION_DAYS`, `SYSLOG_STATS_RETENTION_DAYS`
and `SYSLOG_LOG_RETENTION_DAYS`. A value of `0` disables the respective
retention; both database values are `null` when `SYSLOG_DB_ENABLED=false`.
The endpoint also supports `HEAD` and returns `Cache-Control: max-age=300`.
It does not require `SERVICE_API_TOKEN`.

### Deleting a host

The deletion endpoints require `Authorization: Bearer <SERVICE_API_TOKEN>`; without the variable they answer 404. The viewer calls them from the delete dialog on its hosts page.

| Variant | Messages | Log files | `hosts` entry | `message_stats_history` |
| --- | --- | --- | --- | --- |
| *Delete messages* | deleted | deleted | kept (0 messages) | kept – the history records what was received |
| *Remove host* | deleted | deleted | deleted | deleted |

*Remove host* also removes the host's hourly counts, so a test or junk host does not stay in the daily chart for `SYSLOG_STATS_RETENTION_DAYS`. A message arriving afterwards creates the host again and starts a new history.

DELETE starts a background job and immediately answers **202 Accepted**, with a
`Location` header pointing to `/api/hosts/{host}/deletion`. Poll that route for
`state` (`running`, `done`, `failed`), `variant` (`deleteMessages`, `removeHost`),
`startedAt`, `durationMs`, `deletedMessages`, `deletedFiles`, `deletedHistoryRows`
and, on failure, `error`. Counts reflect committed batches; `deletedHistoryRows`
is 0 for *Delete messages*. The last result per host is retained in memory until
the next deletion of that host or a restart. Without a result the status route
answers 200 with `{"state": "none", …}`; 404 means only that the route is unknown
or deleting is disabled (no `SERVICE_API_TOKEN`).
`GET /api/deletions` returns the retained jobs as an object keyed by hostname
(`{}` when there are none); `?state=running` returns only running jobs. Each
value has the same fields as the individual status route.

Disconnecting or closing the viewer dialog does not stop deletion. A concurrent
DELETE for the same host returns **409 Conflict**. Shutdown cancels running jobs
before closing writers. If jobs are still running when the shutdown timeout ends, the service logs
`Deletion jobs still running at shutdown`. Even a failed job records already
deleted messages in `phylax_syslog_db_rows_deleted_total`. Each committed
deletion batch updates the host's stored-message count atomically. Every job
logs `Host deletion started` at info level and ends with either
`Deleted host messages` (info) or `Host deletion failed` (error, with `error`),
each with variant, counts and `durationMs`. While it runs, it logs
`Host deletion progress` (info, `deleted`, `deletedHistoryRows`, `durationMs`)
at most every 30 seconds, after a committed batch; a job that ends within 30
seconds logs none.

`hosts.message_count` is the number of messages currently stored for the host.
Every flush adds to it, and both database retention and host deletion decrement
it as they delete messages. Messages still buffered in memory are not counted.
If new messages are stored while *Remove host* is deleting its history (a host
that keeps sending), the host entry remains for those messages: its `first_seen`
moves to the oldest of them, so the host appears as new, and the job result
carries `"hostEntryKept": true`. The viewer then says that the host stays in the
list.

## Binaries

Built in the repository root with `npm run build:service` or in `docker-compose_dev.yml`:

| Binary | Purpose |
| --- | --- |
| `phylax-syslog-service` | Main service: UDP receiver, file rotation, health checks |
| `create-fixture-db` | Writes the contract fixture database for the viewer tests |

## Development

Requirements: Go 1.26 or later.

```bash
cd service
go run ./cmd/phylax-syslog-service   # runs in foreground, reads .env

# tests with golden corpus and contract fixture:
go test -race ./...

# code quality:
gofmt ./...
go vet ./...
go mod tidy
```

| Path | Content |
| --- | --- |
| `cmd/phylax-syslog-service/` | Entry point, shutdown, health check and heartbeat subcommands |
| `cmd/create-fixture-db/` | Fixture generator for the viewer's browser tests |
| `internal/config/` | Environment variables and defaults |
| `internal/logging/` | Structured logging (log/slog), JSON or text format |
| `internal/receiver/` | UDP listener, socket statistics, datagram routing |
| `internal/message/` | Parsers (RFC 5424, RFC 3164, Phylax), golden corpus test against Node.js reference |
| `internal/dispatcher/` | Routes datagrams to file and database writers |
| `internal/writer/` | Per-host log files, rotation by time and size, ZIP compression |
| `internal/retention/` | Deletes expired files and archives |
| `internal/database/` | SQLite writes (batched, optional), schema, retention |
| `internal/health/` | Health checks (listeners, database, available disk) |
| `internal/metrics/` | Prometheus metrics (messages, bytes, errors, database writes) |
| `internal/httpapi/` | HTTP handlers for `/health` and `/metrics` |
| `internal/heartbeat/` | Optional UDP heartbeat sender |
| `internal/schedule/` | Cron-like daily job scheduling |
| `internal/fixture/` | Test data for the viewer's contract tests |
| `Dockerfile` | Multi-arch image (linux/amd64, linux/arm64), distroless, non-root |

Rules:

- The service does not log message content (search texts, raw datagrams) to avoid leaking sensitive data.
- Graceful shutdown: on SIGTERM, flush all buffers and close files before exit.
- File names are sanitized against path traversal (`../`, absolute paths).
- Parsers are tested against the Node.js reference implementation with the golden corpus (`internal/message/corpus_test.go`).
- The contract fixture (database and log files) is the source of truth for the viewer's tests; a change in behavior must be reflected there.

## Logging

Service logs (not messages) go to stdout in JSON format (production) or text (development, `LOG_FORMAT=text`). With `SERVICE_LOG_FILE` they are also written to a file, rotated and compressed by [lumberjack](https://github.com/natefinch/lumberjack).

```json
{"level":"info","time":"2026-11-30T21:00:00+01:00","message":"Service started","component":"receiver","port":514}
```

Structured values: `logger.Info("message", logging.Any("count", n))`. See [docs/configuration.md](../docs/configuration.md) for log levels and disabling specific noisy components.

## Monitoring

Health checks and Prometheus metrics at `/health` and `/metrics`:

```bash
curl http://localhost:8091/health | jq
curl http://localhost:8091/metrics
```

The `/health` response includes listener status, database health, available disk, and exit code for the Docker health check. See [docs/monitoring.md](../docs/monitoring.md) for Prometheus alerts and Uptime Kuma integration.

## License

Copyright (C) 2026 Noschvie. AGPL-3.0-or-later, see [../LICENSE](../LICENSE).
