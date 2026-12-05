# Architecture

This document describes how the service is built and how a syslog message travels from the network to a file on disk. Configuration values are described in [configuration.md](configuration.md).

## Overview

```mermaid
flowchart LR
    Sender["Syslog senders<br/>(Tasmota, servers, ...)"] -- "UDP :514" --> Receiver
    subgraph Process["Go process"]
        Receiver["receiver<br/>UDP socket"] --> Dispatcher["dispatcher<br/>message.Parse"]
        Dispatcher --> Writer["writer.FileWriter<br/>one HostLogger per host"]
        Writer -- "rotated file" --> Zipper["compression worker"]
        Retention["retention<br/>daily 00:30"]
        DbWriter["database.Writer<br/>batch every 1 s"]
        Health["httpapi :8091<br/>/health, /metrics"]
        Heartbeat["heartbeat<br/>(optional)"]
    end
    Writer -- "append" --> Files[("hostname.log")]
    Zipper -- "compress" --> Archives[("hostname.date.log.zip")]
    Retention -- "delete expired" --> Archives
    Dispatcher -- "optional" --> DbWriter
    DbWriter -- "insert" --> Db[("syslog.db<br/>SQLite")]
    Db -. "read-only" .-> Viewer["Phylax Syslog Viewer"]
    Heartbeat -- "UDP" --> Monitor["Monitoring"]
```

Messages are handed from component to component by direct function calls; there is no internal message queue between receiving and buffering. The only queue is the channel of rotated files waiting for compression in the background.

## Components

All code is in `service/` (Go module `github.com/noschvie/phylax-syslog-service`).

| Component | Package / file | Responsibility |
| --- | --- | --- |
| Entry point | `cmd/phylax-syslog-service` | Starts all components, periodic flush timer, HTTP server, signal handling and graceful shutdown; subcommands `version` and `healthcheck` |
| Configuration | `internal/config` | Loads `.env`, reads and validates the environment variables, creates the log directory |
| Service logger | `internal/logging` | `log/slog` for the service's own logs: JSON or text (`LOG_FORMAT`) to stdout |
| Receiver | `internal/receiver` | UDP socket (`udp4`, `0.0.0.0`), receive buffer size, datagrams up to 64 KiB; kernel statistics from `/proc/net/udp` |
| Parser | `internal/message` | Decodes and parses a datagram and formats the log line; port of the Node.js `SyslogMessage`, checked against the golden corpus |
| Dispatcher | `internal/dispatcher` | Parses each datagram and hands it to the file writer and the database writer |
| File writer | `internal/writer` | One `HostLogger` per host (limited, idle ones are released): buffering, writing, rotation by date and size, ZIP compression |
| Retention | `internal/retention` | Deletes rotated files and archives older than the retention period |
| Database writer | `internal/database` | Optional (`SYSLOG_DB_ENABLED`): writes every message into the SQLite database in batches, maintains the hosts table, schema migrations, database retention, see [database.md](database.md) |
| Health | `internal/health` | Evaluates the health checks |
| Metrics | `internal/metrics` | Metric definitions (Prometheus Go client) |
| HTTP server | `internal/httpapi` | `GET /health` and `GET /metrics` |
| Heartbeat | `internal/heartbeat` | Optionally sends `HEARTBEAT\|<count>\|<ISO time>\|phylax-syslog-service` via UDP at a fixed interval |
| Schedule | `internal/schedule` | Next run of the daily jobs (00:30 files, 00:45 database) in local time |
| Fixture | `internal/fixture`, `cmd/create-fixture-db` | Contract fixture database for the viewer tests |

## Message Parsing

Each datagram is decoded as UTF-8 (invalid bytes become U+FFFD) and the parsers are tried in this order. The first one that matches wins:

| Order | Format | Example |
| --- | --- | --- |
| 1 | RFC 5424 | `<134>1 2026-07-24T20:17:27.953+01:00 tasmota-9FBF00 tasmota - - - MQT: ...` |
| 2 | RFC 3164 | `<14>Nov 30 21:00:00 server01 TestApp[123]: Hello` |
| 3 | Phylax ISO format | `<14>2026-11-30 21:00:00,123 server01 TestApp: Hello` (only with `<PRI>`) |
| 4 | Fallback | anything else |

The parser extracts priority (facility and level), timestamp, hostname, tag and message text.

Line terminators and NUL bytes at the end of a datagram (`\n`, `\r\n`, `\0`), which many senders append, are removed before parsing. Line breaks inside a message are kept in the parsed value; multi-line messages are parsed completely.

- **RFC 5424**: the timestamp is parsed with its offset (`Z`, `+01:00`, `-03:30`, fractions of any length). `-` (NILVALUE) as timestamp or hostname is replaced by the reception time or the sender address. The APP-NAME becomes the tag. STRUCTURED-DATA (`[id param="value" ...]`, also with spaces and escaped characters in values) is separated from the message and kept in the `structuredData` property; it is not written to the log file. The message text is kept unchanged, a leading BOM is removed.
- **RFC 3164** has no year in the timestamp. Of the previous, current and next year, the one that puts the timestamp closest to the reception time is used: a sender clock a little ahead stays in the current year, "Dec 31" received on 1 January belongs to the previous year, "Jan 1" received on 31 December to the next.
- **Fallback:** the complete raw message (including `<PRI>`) is stored as message text, the sender's IP address becomes the hostname, and the reception time becomes the timestamp. A message that ends up in a file named after an IP address therefore usually means that its format was not recognized.


### Output line format

Timestamps are written in local time of the container (see `TZ` in [configuration.md](configuration.md#time-zone)).

| `SYSLOG_LOG_FORMAT` | Line |
| --- | --- |
| `standard` (default) | `TIMESTAMP HOSTNAME [TAG] MESSAGE` |
| `extended` | `RECEPTION_TIME SENDER_ADDRESS TIMESTAMP HOSTNAME [TAG] MESSAGE` |

`TIMESTAMP` has the form `yyyy-MM-dd HH:mm:ss.fff`. `[TAG]` is omitted when the message has no tag. Fields are separated by single spaces.

Every message is written as exactly one line. Control characters in hostname, tag and message are escaped like rsyslog does, as `#` followed by the three-digit octal code; tabs are kept:

| Character | Written as |
| --- | --- |
| line feed `\n` | `#012` |
| carriage return `\r` | `#015` |
| escape `\x1b` | `#033` |
| other characters below 0x20, DEL | `#000` … `#037`, `#177` |

A multi-line stack trace therefore appears as `Exception: boom#012    at foo (app.js:1)#012    at ...`. To restore the line breaks when reading a file: `sed 's/#012/\n/g' host.log`.

## Writing and Rotation

### Buffering

Writing a message only formats the line and appends it to the buffer of its host's `HostLogger`. A timer calls `Flush()` on all loggers every `SYSLOG_FLUSH_INTERVAL` milliseconds; a buffer of more than 64 KB is written right away. A flush appends the lines to the file and syncs it to disk.

All operations of one logger (buffering, writing, rotating) hold the logger's lock and therefore run strictly one after another. If a write fails, the lines not yet written stay in the buffer and are retried with the next flush (at most 100,000 lines are kept; beyond that the oldest are dropped and an error is logged).

### File names

| File | Meaning |
| --- | --- |
| `<host>.log` | Active file, currently being written |
| `<host>.<YYYY-MM-DD>.log` | Rotated file, waiting for compression |
| `<host>.<YYYY-MM-DD>.<n>.log` | Further rotation on the same day (`n` = 1, 2, ...) |
| `<host>.<YYYY-MM-DD>[.<n>].log.zip` | Compressed archive; the `.log` is deleted after successful compression |

`<host>` is the parsed hostname with every character outside `a-z A-Z 0-9 . _ -` replaced by `_`. The date in a rotated file name is the day the messages in that file were received.

### Rotation triggers

- **Daily:** at local midnight, checked with every message and once a minute. Lines still buffered from the previous day are written to the old file first, then the file is rotated.
- **Size:** when the file size on disk plus the buffered bytes exceed `SYSLOG_FILE_SIZE_LIMIT`.

Empty files are not rotated. When a logger is created for an existing `<host>.log` (after a restart or after an idle logger was released), the file's size is taken into account, and a file last written on an earlier day is rotated under that day.

### Compression

Rotated files are queued for a background worker, which compresses them one at a time (best compression) and then deletes the rotated file. Each archive contains the single file under its base name.

### Retention

The retention deletes rotated files (`<host>.<date>[.<n>].log`) and archives (`….log.zip`) whose **file-name date** is more than `SYSLOG_LOG_RETENTION_DAYS` days before today. With the default of 30 days, a file dated exactly 30 days ago is kept and one dated 31 days ago is deleted. The active `<host>.log`, other files and directories are never touched.

It runs once at startup and then daily at 00:30 local time (after the midnight rotation). Runs never overlap; failures are logged and retried with the next run. Every run logs one info line, also when nothing expired (`No expired log files` or `Deleted <n> expired log files`), with `count`, `olderThan` and `durationMs`. `SYSLOG_LOG_RETENTION_DAYS=0` disables it.

### Logger limit and idle release

Each host with its own file has a `HostLogger` in memory, with its file kept open. Because hostnames come from the network and can be spoofed, their number is limited:

- **Limit** (`SYSLOG_MAX_LOGGERS`, default 1000): when the limit is reached, messages of hosts without a logger are written to the shared file `_overflow.log`. The hostname is part of every line, so nothing is lost. A warning with the number of affected messages is logged at most once per minute.
- **Idle release** (`SYSLOG_LOGGER_IDLE_TIMEOUT`, default 1 hour): after each periodic flush, loggers of hosts that sent nothing for that long and have nothing buffered are removed from memory and their file is closed, which frees their slot. The file stays; the next message of that host creates a new logger for it.

Loggers are keyed by the sanitized file name, so hostnames that map to the same file share one logger.

## Health and Metrics

`internal/httpapi` serves `GET /health` and `GET /metrics` on `HEALTH_HOST:HEALTH_PORT` (default `127.0.0.1:8091`). An error of this server is logged but does not stop the service.

- `internal/health` evaluates the checks `udp`, `storage`, `flush`, `compression`, `retention`, `loggers` and `database` from the state the components keep (last write error per logger, last flush, last compression and retention result, last overflow, database state). Only a `fail` answers `503`.
- `internal/metrics` defines all metrics. Components increment counters where things happen; gauges for the current state (active loggers, buffered lines, queue length, database size) are read from the components on every scrape.

Checks, metrics and examples: [monitoring.md](monitoring.md).

## Startup and Shutdown

**Startup**

1. Load `.env`, set up the service logger, load and validate the configuration, create the log directory if needed (exit code 1 if a value is invalid or the directory is not writable).
2. Start the file writer and its compression worker.
3. Start the retention (first cleanup right away, then daily at 00:30).
4. Open the database, create or migrate it, start the batch timer and the database retention (if `SYSLOG_DB_ENABLED`).
5. Bind the UDP socket and configure the receive buffer.
6. Start the HTTP server and the heartbeat sender (if enabled); `/health` reports `startup: fail` until here.
7. Log `phylax-syslog-service started` and start the periodic flush timer.

**Shutdown** (`SIGTERM`, `SIGINT`)

1. Stop the flush timer and the heartbeat sender.
2. Flush all loggers, then close the UDP socket (no new messages).
3. Flush and close all log files; wait up to 60 seconds for a running compression.
4. Write the last batch to the database, fold the WAL into the database file and close it.
5. Stop the retention schedule and the HTTP server.
6. Exit with code 0.

| Trigger | Exit code |
| --- | --- |
| `SIGTERM`, `SIGINT` | `0` |
| configuration error or failed start (e.g. port in use) | `1` |

Docker's `stop_grace_period` in the Compose files is 30 seconds. A very large compression that is still running at that point is cut off by `SIGKILL`; the uncompressed rotated file remains on disk.

## Service Logs

The service logs its own events to stdout (`docker compose logs`), as JSON with `LOG_FORMAT=json` (default):

```json
{"time":"2026-12-01T15:48:20.565+01:00","level":"INFO","msg":"Log retention started","retentionDays":30,"schedule":"daily 00:30"}
```

or as `key=value` text with `LOG_FORMAT=text`. Levels: `DEBUG`, `INFO`, `WARN`, `ERROR`. Received messages are logged only at `debug` level.

## Origin

The service started as a port of an earlier C# implementation to Node.js (Windows-specific parts such as the Windows service, installer and the ACG integration were not ported) and was then ported to Go ([design](design/service-go-design-v0.2.md), [working documents](go-port/README.md)). The Go service reproduces the behaviour of the Node.js implementation: the golden corpus in `test/contract/corpus` records how Node.js parsed and formatted each datagram, and the contract tests in `test/contract` were run against both.

| C# | Node.js | Go (`service/`) |
| --- | --- | --- |
| `SyslogService.cs` | `src/syslog/syslogService.js` | `internal/receiver` |
| `SyslogMessage.cs` | `src/syslog/syslogMessage.js` | `internal/message` |
| `SyslogLogger.cs` | `src/syslog/syslogLogger.js` | `internal/writer` |
| `SyslogLogZipper.cs` (SharpZipLib) | `src/syslog/logZipper.js` (archiver) | `internal/writer` (`archive/zip`) |
| `TmcsSyslogApplication.cs` | `src/index.js`, `src/syslog/syslogManager.js` | `cmd/phylax-syslog-service`, `internal/dispatcher` |
| `app.config` | environment variables / `.env` | environment variables / `.env` |
| log4net | pino | `log/slog` |
