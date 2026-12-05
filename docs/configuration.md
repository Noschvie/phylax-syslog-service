# Configuration

The service is configured exclusively through environment variables. `.env.example` is the template for all of them.

## Where values come from

| Run mode | Source |
| --- | --- |
| Docker Compose | `.env` is used twice: Compose substitutes `${VAR:-default}` in the `environment:` block, and `env_file: .env` passes all entries into the container. Values in `environment:` take precedence over `env_file`. |
| Local (`go run`) | Real environment variables, then `.env` in the current working directory (read before anything else, also for `LOG_FORMAT` and `LOG_LEVEL`). Real environment variables win, also when they are empty. |

All values are validated at startup. An empty value means the default. An invalid value (e.g. a port outside 1–65535, an interval of 0 or `HEARTBEAT_ENABLED=yes`; booleans are only `true` or `false`) stops the service with an error message and exit code 1.

## Environment Variables

### General

| Variable | Default | Description |
| --- | --- | --- |
| `LOG_FORMAT` | `json` | Format of the service's own logs: `json` (for log collectors) or `text` (readable, for development). Replaces `NODE_ENV` of the Node.js implementation, which is no longer read. |
| `LOG_LEVEL` | `info` | Level of the service's own logs: `debug`, `info`, `warn`, `error` (`trace` and `fatal` of the Node.js implementation still work and mean `debug` and `error`) |
| `SERVICE_LOG_FILE` | empty; Compose: `/var/log/phylax-service/phylax-syslog-service.log` | Writes the service's own logs also to this file, in addition to stdout. Empty = stdout only. In Compose the file is in `./volumes/service-log`; set the variable empty in `.env` to turn it off. A file that cannot be written never stops the service: it reports this once on stderr and keeps logging to stdout. |
| `SERVICE_LOG_MAX_SIZE` | `10` | Size in MB at which the service log file is rotated (`phylax-syslog-service-<time>.log.gz`, compressed) |
| `SERVICE_LOG_MAX_BACKUPS` | `5` | Rotated service log files to keep, `0` = all |
| `SERVICE_LOG_MAX_AGE` | `30` | Days after which rotated service log files are deleted, `0` = never |
| `TZ` | `Europe/Berlin` (Compose) | Time zone for timestamps in the log files, see [Time Zone](#time-zone) |

### Receiver

| Variable | Default | Description |
| --- | --- | --- |
| `SYSLOG_PORT` | `514` | UDP port to listen on (1–65535) |
| `SYSLOG_UDP_BUFFER_SIZE` | `1048576` (1 MiB) | Socket receive buffer in bytes. Messages arriving in a burst wait here; when it is full, the kernel drops them. Linux caps the value at `net.core.rmem_max` of the host and the service logs a warning; see [deployment.md](deployment.md#udp-receive-buffer). The effective size is logged at startup and exported as metric. |

### Log files

| Variable | Default | Description |
| --- | --- | --- |
| `SYSLOG_LOG_DIR` | `/var/log/syslog` (`.env.example`, Compose); without any value: `logs/` in the project directory | Directory for the log files. Relative paths are resolved against the working directory. Created at startup if missing; must be writable. **In Docker it must match the container side of the volume mount** (`/var/log/syslog`). |
| `SYSLOG_FILE_SIZE_LIMIT` | `52428800` (50 MB) | Size in bytes at which the active file is rotated. Must be greater than 1 MB. |
| `SYSLOG_LOG_FORMAT` | `standard` | `standard`: `TIMESTAMP HOSTNAME [TAG] MESSAGE`<br>`extended`: `RECEPTION_TIME SENDER_ADDRESS TIMESTAMP HOSTNAME [TAG] MESSAGE` |
| `SYSLOG_FLUSH_INTERVAL` | `5000` | Interval in milliseconds in which buffered lines are written to disk. Lower values mean fresher files and more write operations (relevant for SD cards). |

### Retention

| Variable | Default | Description |
| --- | --- | --- |
| `SYSLOG_LOG_RETENTION_DAYS` | `30` | Rotated files and `.zip` archives whose file-name date is older than this many days are deleted at startup and daily at 00:30 local time. `0` keeps everything. Details: [architecture.md](architecture.md#retention) |

### Message database

| Variable | Default | Description |
| --- | --- | --- |
| `SYSLOG_DB_ENABLED` | `false` | Write every message into a SQLite database in addition to the log files (data source of the Phylax Syslog Viewer) |
| `SYSLOG_DB_PATH` | `/var/lib/phylax/syslog.db` | Database file. In Docker inside the data volume (`./volumes/data`); locally e.g. `./data/syslog.db` |
| `SYSLOG_DB_FLUSH_INTERVAL` | `1000` | Milliseconds between two database batches |
| `SYSLOG_DB_RETENTION_DAYS` | `14` | Delete messages older than this many days from the database (startup and daily at 00:45). Independent of `SYSLOG_LOG_RETENTION_DAYS`. `0` keeps everything. |
| `SYSLOG_STATS_RETENTION_DAYS` | `400` | Delete hourly message counts (`message_stats_history`, data of the daily chart in the viewer) older than this many days, in the same run as `SYSLOG_DB_RETENTION_DAYS`. Independent of the message retention, so the counts can cover more days than the messages; keep it ≥ 31. Shortening later is possible, extending does not bring back deleted counts. `0` keeps everything. |

Details: [database.md](database.md)

### Health and metrics

| Variable | Default | Description |
| --- | --- | --- |
| `HEALTH_HOST` | `127.0.0.1` | Bind address of the HTTP endpoint (`/health`, `/metrics`). `0.0.0.0` makes it reachable from outside the container; then also publish the port. |
| `HEALTH_PORT` | `8091` | TCP port of the HTTP endpoint. The Docker health check uses it as well. |

Details: [monitoring.md](monitoring.md)

### Logger limits

| Variable | Default | Description |
| --- | --- | --- |
| `SYSLOG_MAX_LOGGERS` | `1000` | Maximum number of hosts with their own log file in memory. Further hosts are written to `_overflow.log`. Must be greater than 0. |
| `SYSLOG_LOGGER_IDLE_TIMEOUT` | `3600000` (1 h) | Milliseconds without messages after which a host's logger is released from memory (the file stays). `0` = never release. |

Details: [architecture.md](architecture.md#logger-limit-and-idle-release)

### Heartbeat (optional)

| Variable | Default | Description |
| --- | --- | --- |
| `HEARTBEAT_ENABLED` | `false` | `true` or `false` |
| `HEARTBEAT_DESTINATION` | `127.0.0.1` | Host or IP the heartbeat is sent to |
| `HEARTBEAT_PORT` | `11514` | UDP port of the receiver |
| `HEARTBEAT_INTERVAL` | `5000` | Interval in milliseconds |

Payload: `HEARTBEAT|<counter>|<ISO 8601 UTC time>|phylax-syslog-service`

### Docker Compose only

| Variable | Default | Description |
| --- | --- | --- |
| `USER_ID` / `GROUP_ID` | `1000` / `1000` | User the container runs as. The host directories `volumes/logs`, `volumes/service-log` and `volumes/data` must be writable for this user. |

## Typical `.env` Files

**Docker (production)**

```ini
LOG_FORMAT=json
LOG_LEVEL=info
SYSLOG_PORT=514
SYSLOG_LOG_DIR=/var/log/syslog
TZ=Europe/Vienna
HEARTBEAT_ENABLED=false
```

**Docker (development)**

```ini
LOG_FORMAT=text
LOG_LEVEL=debug
SYSLOG_LOG_DIR=/var/log/syslog
SYSLOG_LOG_FORMAT=extended
TZ=Europe/Vienna
```

**Local (`go run`, `.env` in `service/`)**

```ini
LOG_FORMAT=text
SYSLOG_PORT=5514
SYSLOG_LOG_DIR=./logs
TZ=Europe/Vienna
```

Port 514 needs root privileges outside a container, so use a port above 1023 locally.

> `.env.example` is prepared for Docker (`SYSLOG_LOG_DIR=/var/log/syslog`). For local runs change it to a writable directory such as `./logs`, otherwise the service stops with `SYSLOG_LOG_DIR directory is not accessible`. The other way round, `./logs` in a Docker setup writes the files inside the container instead of the volume, and they are lost when the container is recreated.

Several environments can be kept side by side with `--env-file`:

```bash
docker compose --env-file .env.prod up -d
```

`.env` files are listed in `.gitignore`. Do not commit them.

## Time Zone

Timestamps in the log files are written in the **local time of the process**. In Docker this is controlled with `TZ`; the image contains the time zone database, so any IANA time zone name works (`Europe/Vienna`, `Europe/Berlin`, `UTC`, ...).

```yaml
environment:
  - TZ=${TZ:-Europe/Berlin}
```

Alternatively, inherit the host's time zone (Linux hosts only):

```yaml
volumes:
  - /etc/localtime:/etc/localtime:ro
  - /etc/timezone:/etc/timezone:ro
```

Check the effective time zone: the service logs carry the offset in every timestamp.

```bash
docker compose logs phylax-syslog | head -1    # "time":"2026-12-01T15:48:20.565+01:00"
```

Notes:

- An invalid `TZ` value silently falls back to UTC; check for typos if timestamps are off by one or two hours.
- Daily rotation happens at local midnight of the configured time zone.
- RFC 5424 timestamps carry their own offset and are converted correctly; RFC 3164 timestamps have no zone and are interpreted as local time.
- The service logs (`docker compose logs`) use RFC 3339 timestamps with the offset of `TZ`.

## Adding a New Variable

1. Read and validate it in `service/internal/config/config.go` (and add a case to `config_test.go`). Exception: variables of the service's own logging (`LOG_*`, `SERVICE_LOG_*`) are read in `service/internal/logging`, because the logger starts before the configuration is loaded.
2. Add it with a comment to `.env.example`.
3. Add it to the `environment:` block of `docker-compose.yml` and `docker-compose_dev.yml`.
4. Document it in this file.
