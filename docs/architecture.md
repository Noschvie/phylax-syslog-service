# Architecture

This document describes how the service is built and how a syslog message travels from the network to a file on disk. Configuration values are described in [configuration.md](configuration.md).

## Overview

```mermaid
flowchart LR
    Sender["Syslog senders<br/>(Tasmota, servers, ...)"] -- "UDP :514" --> Service
    subgraph Process["Node.js process"]
        Service["SyslogService<br/>UDP socket"] --> Parser["SyslogMessage<br/>parser"]
        Parser --> Manager["SyslogManager<br/>routes by hostname"]
        Manager --> Logger["SyslogLogger<br/>one per host"]
        Logger -- "rotated file" --> Zipper["LogZipper<br/>WorkQueue"]
        Retention["LogRetention<br/>daily 00:30"]
        DbWriter["DatabaseWriter<br/>batch every 1 s"]
        Health["HTTP server :8080<br/>/health, /metrics"]
        Heartbeat["HeartbeatSender<br/>(optional)"]
    end
    Logger -- "append" --> Files[("hostname.log")]
    Zipper -- "compress" --> Archives[("hostname.date.log.zip")]
    Retention -- "delete expired" --> Archives
    Manager -- "optional" --> DbWriter
    DbWriter -- "insert" --> Db[("syslog.db<br/>SQLite")]
    Db -. "read-only" .-> Viewer["Phylax Syslog Viewer"]
    Heartbeat -- "UDP" --> Monitor["Monitoring"]
```

Messages are handed from component to component by direct method calls; there is no internal message queue between receiving and buffering. The only queue (`WorkQueue`) is used for compressing rotated files in the background.

## Components

| Component | File | Responsibility |
| --- | --- | --- |
| Entry point | `src/index.js` | Starts all components, periodic flush timer, HTTP server, signal handling and graceful shutdown |
| HTTP server | `src/httpServer.js` | `GET /health` and `GET /metrics` |
| Health | `src/health.js` | Evaluates the health checks |
| Metrics | `src/metrics.js`, `src/utils/metricsRegistry.js` | Metric definitions and Prometheus exposition |
| Environment | `src/utils/env.js` | Loads `.env` (dotenv) before any other module reads `process.env` |
| Configuration | `src/config.js` | Reads and validates the environment variables, creates the log directory |
| Service logger | `src/utils/logger.js` | pino instance for the service's own logs (JSON to stdout, `pino-pretty` when `NODE_ENV=development`) |
| `SyslogService` | `src/syslog/syslogService.js` | UDP socket (`udp4`, `0.0.0.0`), sets receive/send buffer sizes, creates a `SyslogMessage` per datagram |
| `SyslogMessage` | `src/syslog/syslogMessage.js` | Parses a raw message and formats the output line |
| `SyslogManager` | `src/syslog/syslogManager.js` | Keeps one `SyslogLogger` per host (limited, idle ones are released), flushes all loggers, coordinates start/stop |
| `SyslogLogger` | `src/syslog/syslogLogger.js` | Buffers lines for one host, appends them to the file, rotates by date and size |
| `LogZipper` | `src/syslog/logZipper.js` | Compresses rotated files to ZIP (level 9) and deletes the original |
| `LogRetention` | `src/syslog/logRetention.js` | Deletes rotated files and archives older than the retention period (node-cron) |
| `DatabaseWriter` | `src/db/databaseWriter.js` | Optional (`SYSLOG_DB_ENABLED`): writes every message into the SQLite database in batches, maintains the hosts table, database retention |
| Schema | `src/db/schema.js` | Schema and migrations of the database, see [database.md](database.md) |
| `WorkQueue` | `src/utils/workQueue.js` | Sequential FIFO queue for asynchronous tasks (used by `LogZipper`) |
| `HeartbeatSender` | `src/heartbeat/heartbeatSender.js` | Optionally sends `HEARTBEAT\|<count>\|<ISO time>\|phylax-syslog-service` via UDP at a fixed interval |

## Message Parsing

Each datagram is decoded as UTF-8 and the parsers are tried in this order. The first one that matches wins:

| Order | Format | Example |
| --- | --- | --- |
| 1 | RFC 5424 | `<134>1 2026-07-24T20:17:27.953+01:00 tasmota-9FBF00 tasmota - - - MQT: ...` |
| 2 | RFC 3164 | `<14>Nov 30 21:00:00 server01 TestApp[123]: Hello` |
| 3 | Phylax ISO format | `<14>2026-11-30 21:00:00,123 server01 TestApp: Hello` |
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

`SyslogLogger.log()` only formats the line and appends it to an in-memory buffer. A timer in `index.js` calls `flush()` on all loggers every `SYSLOG_FLUSH_INTERVAL` milliseconds.

All file operations of one logger (append, rotate) are chained into a single promise chain and therefore run strictly one after another. The buffer is swapped out *before* a write starts, so messages that arrive during a write go into the next flush. If a write fails, the lines are put back in front of the buffer and retried with the next flush (at most 100,000 lines are kept; beyond that the oldest are dropped and an error is logged).

### File names

| File | Meaning |
| --- | --- |
| `<host>.log` | Active file, currently being written |
| `<host>.<YYYY-MM-DD>.log` | Rotated file, waiting for compression |
| `<host>.<YYYY-MM-DD>.<n>.log` | Further rotation on the same day (`n` = 1, 2, ...) |
| `<host>.<YYYY-MM-DD>[.<n>].log.zip` | Compressed archive; the `.log` is deleted after successful compression |

`<host>` is the parsed hostname with every character outside `a-z A-Z 0-9 . _ -` replaced by `_`. The date in a rotated file name is the day the messages in that file were received.

### Rotation triggers

- **Daily:** with the first message after local midnight. Lines still buffered from the previous day are written to the old file first, then the file is rotated. A host that sends nothing after midnight is rotated with its next message.
- **Size:** when the file size on disk plus the buffered bytes exceed `SYSLOG_FILE_SIZE_LIMIT`.

Empty files are not rotated. When a logger is created for an existing `<host>.log` (after a restart or after an idle logger was released), the file's size is taken into account, and a file last written on an earlier day is rotated under that day with the next message.

### Compression

Rotated files are passed to `LogZipper`, which processes them one at a time through the `WorkQueue`. Each archive contains the single file under its base name.

### Retention

`LogRetention` deletes rotated files (`<host>.<date>[.<n>].log`) and archives (`….log.zip`) whose **file-name date** is more than `SYSLOG_LOG_RETENTION_DAYS` days before today. With the default of 30 days, a file dated exactly 30 days ago is kept and one dated 31 days ago is deleted. The active `<host>.log`, other files and directories are never touched.

It runs once at startup and then daily at 00:30 local time (after the midnight rotation). Runs never overlap; failures are logged and retried with the next run. `SYSLOG_LOG_RETENTION_DAYS=0` disables it.

### Logger limit and idle release

Each host with its own file has a `SyslogLogger` in memory. Because hostnames come from the network and can be spoofed, their number is limited:

- **Limit** (`SYSLOG_MAX_LOGGERS`, default 1000): when the limit is reached, messages of hosts without a logger are written to the shared file `_overflow.log`. The hostname is part of every line, so nothing is lost. A warning with the number of affected messages is logged at most once per minute.
- **Idle release** (`SYSLOG_LOGGER_IDLE_TIMEOUT`, default 1 hour): after each periodic flush, loggers of hosts that sent nothing for that long and have nothing buffered are removed from memory, which frees their slot. The file stays; the next message of that host creates a new logger for it.

Loggers are keyed by the sanitized file name, so hostnames that map to the same file share one logger.

## Health and Metrics

`src/httpServer.js` serves `GET /health` and `GET /metrics` on `HEALTH_HOST:HEALTH_PORT` (default `127.0.0.1:8080`). An error of this server is logged but does not stop the service.

- `src/health.js` evaluates the checks `udp`, `storage`, `flush`, `compression`, `retention` and `loggers` from the state the components keep (last write error per logger, last flush, last compression and retention result, last overflow). Only a `fail` answers `503`.
- `src/metrics.js` defines all metrics. Components increment counters where things happen; gauges for the current state (active loggers, buffered lines, queue length) are read from the components on every scrape. `src/utils/metricsRegistry.js` renders them in Prometheus text format without an external library.

Checks, metrics and examples: [monitoring.md](monitoring.md).

## Startup and Shutdown

**Startup**

1. Load and validate configuration, create the log directory if needed (aborts with an error if it is not writable).
2. Start `LogZipper` and its `WorkQueue`.
3. Start `LogRetention` (first cleanup runs in the background).
4. Open the database, create or migrate it, start the batch timer and the database retention (if `SYSLOG_DB_ENABLED`).
5. Bind the UDP socket and configure buffer sizes.
6. Start the heartbeat sender (if enabled).
7. Start the periodic flush timer and the HTTP server.

**Shutdown** (`SIGTERM`, `SIGINT`, uncaught exception or unhandled rejection)

1. Stop the flush timer, the heartbeat sender and the HTTP server.
2. Close the UDP socket (no new messages).
3. Flush all loggers and wait for pending writes.
4. Write the last batch to the database, fold the WAL into the database file and close it.
5. Stop the retention schedule and the `WorkQueue`; a running compression is awaited for up to 60 seconds.
6. Exit.

The shutdown runs only once; further signals during the shutdown are logged as `Shutdown already in progress`.

| Trigger | Exit code |
| --- | --- |
| `SIGTERM`, `SIGINT` | `0` |
| uncaught exception, unhandled rejection (also during a running shutdown) | `1` |
| error while stopping a component | `1` |
| configuration error or failed start (e.g. port in use) | `1` |

Docker's `stop_grace_period` in the Compose files is 30 seconds. A very large compression that is still running at that point is cut off by `SIGKILL`; the uncompressed rotated file remains on disk.

## Service Logs

The service logs its own events as JSON lines to stdout (`docker compose logs`). Example:

```json
{"level":30,"time":1796071760135,"pid":7,"hostname":"8c0108b9e5bd","component":"SyslogService","msg":"Syslog service listening on 0.0.0.0:514"}
```

Levels: 10 trace, 20 debug, 30 info, 40 warn, 50 error, 60 fatal. Errors carry an `err` object with message and stack trace.

## Origin

The service is a port of an earlier C# implementation. Windows-specific parts (Windows service, installer) and the ACG integration were not ported.

| C# | Node.js |
| --- | --- |
| `SyslogService.cs` | `src/syslog/syslogService.js` |
| `SyslogMessage.cs` | `src/syslog/syslogMessage.js` |
| `SyslogLogger.cs` | `src/syslog/syslogLogger.js` |
| `SyslogLogZipper.cs` (SharpZipLib) | `src/syslog/logZipper.js` (archiver) |
| `TmcsSyslogApplication.cs` | `src/index.js`, `src/syslog/syslogManager.js` |
| `app.config` | environment variables / `.env` |
| log4net | pino |
