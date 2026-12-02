# Message Database

With `SYSLOG_DB_ENABLED=true` the service writes every received message into a SQLite database, **in addition** to the log files. The database is the data source of the Phylax Syslog Viewer (web GUI, see [design/viewer-design-v0.2.md](design/viewer-design-v0.2.md)). The log files remain the long-term archive.

This document is the reference for the schema. It is the contract between the service (writer) and the viewer (reader): the migrations in `service/internal/database/writer.go` and this page must always match.

## File and Access

| | |
| --- | --- |
| Path | `SYSLOG_DB_PATH`, default `/var/lib/phylax/syslog.db` (Docker volume `./volumes/data`) |
| Engine | SQLite via `modernc.org/sqlite` (pure Go, no CGO; the viewer uses the same driver) |
| Journal mode | WAL: one writer, any number of readers, readers never block the writer |
| Writer | Only the service. One transaction per batch (`SYSLOG_DB_FLUSH_INTERVAL`, default 1 s) |
| Readers | Open the file read-only (`mode=ro` / `readOnly`) with a `busy_timeout`. Readers need access to the `-shm` file, so they run with the same UID (1000) and the directory must be writable for it. |
| File system | Local only. SQLite locking is not reliable on NFS or SMB shares. |

Additional files next to the database while the service runs: `syslog.db-wal` (recent changes) and `syslog.db-shm` (shared index). On a clean stop the service folds the WAL into the main file.

## Identification and Versioning

| Pragma | Value | Meaning |
| --- | --- | --- |
| `application_id` | `0x50484C58` (`1346915416`, "PHLX") | Marks the file as a Phylax message store |
| `user_version` | `4` | Schema version = number of applied migrations |

- On start the service creates a new database or applies the missing migrations, each in its own transaction.
- It refuses a file with another `application_id` (or tables but no id) and a `user_version` newer than it supports. It does not modify such files.
- A reader checks both pragmas and must not interpret a database with an unknown version.
- Migrations are only ever added, never changed after a release. A change that breaks readers needs a new version and an updated viewer in the same release.

## Schema (version 4)

### `messages`

One row per received message.

| Column | Type | Content |
| --- | --- | --- |
| `id` | `INTEGER PRIMARY KEY` | Ascending in insert order (= reception order). Used for paging and the live view (`WHERE id > ?`). |
| `received_at` | `INTEGER NOT NULL` | Reception time, Unix milliseconds UTC |
| `timestamp` | `INTEGER NOT NULL` | Message time, Unix milliseconds UTC. Parsed from the message; the reception time for unparsed messages and NILVALUE timestamps. RFC 3164 times (no zone) are interpreted in the `TZ` of the service. |
| `sender` | `TEXT` | IP address the datagram came from |
| `hostname` | `TEXT NOT NULL` | Parsed hostname; the sender address for unparsed messages |
| `facility` | `INTEGER` | 0–23 (`kern` … `local7`) |
| `severity` | `INTEGER` | 0 emergency, 1 alert, 2 critical, 3 error, 4 warning, 5 notice, 6 info, 7 debug |
| `tag` | `TEXT` | Tag (RFC 3164) or APP-NAME (RFC 5424); `NULL` if none |
| `message` | `TEXT NOT NULL` | Message text as received: line breaks are **not** escaped (unlike in the log files) |
| `format` | `TEXT NOT NULL` | `rfc5424`, `rfc3164`, `phylax` or `fallback` (not recognized, raw text) |
| `structured_data` | `TEXT` | Raw RFC 5424 STRUCTURED-DATA, e.g. `[exampleSDID@32473 iut="3"]`; `NULL` if none |

Indexes:

| Index | Columns | For |
| --- | --- | --- |
| `messages_received_at_severity_hostname` | `received_at, severity, hostname` | Time ranges, retention; covers the overview figures (version 2) |
| `messages_hostname_received_at_severity` | `hostname, received_at, severity` | Filter by host; covers the top hosts of the overview (version 2) |
| `messages_severity_received_at` | `severity, received_at` | Filter by severity |

### Text search (no full-text index since version 4)

Up to version 3 an FTS5 index `messages_fts` with the triggers `messages_fts_insert` and `messages_fts_delete` existed. Version 4 drops them: full-text search is not a core function, and the index cost space as well as insert and retention time. Free pages are returned by the incremental vacuum of the next retention run.

The viewer filters text like its live view: every word (split at white space, lower case) must occur anywhere in message, tag or hostname. SQLite's `lower()` folds A–Z only, so non-ASCII letters match case-sensitively.

```sql
SELECT *
FROM messages
WHERE instr(lower(message || char(0) || coalesce(tag, '') || char(0) || hostname), '9fbf') > 0
  AND instr(lower(message || char(0) || coalesce(tag, '') || char(0) || hostname), 'link') > 0
ORDER BY id DESC
LIMIT 100;
```

There is no index for this filter: the query reads messages newest first until a page is full. Frequent words return quickly; rare words without a time range or host filter read the whole table and can run into the 5 s query timeout of the viewer.

### `hosts`

One row per hostname, updated by the writer with every batch.

| Column | Type | Content |
| --- | --- | --- |
| `hostname` | `TEXT PRIMARY KEY` | Hostname as in `messages.hostname` |
| `sender` | `TEXT` | Last sender address |
| `first_seen` | `INTEGER NOT NULL` | First reception, Unix milliseconds UTC |
| `last_seen` | `INTEGER NOT NULL` | Last reception, Unix milliseconds UTC |
| `message_count` | `INTEGER NOT NULL` | Messages since first seen; **not** reduced by the retention |
| `last_severity` | `INTEGER` | Severity of the last message |

### `message_stats_hourly`

Message counts per hour, host and severity (version 3), so that the overview of the viewer does not read the messages of the last 24 h. Triggers on `messages` keep it in sync: `messages_stats_insert` increments, `messages_stats_delete` decrements and removes a row whose count drops to 0, `messages_stats_update` moves a message when `received_at`, `hostname` or `severity` change (the service never updates messages; the e2e seed does). The migration fills the table from the existing messages.

| Column | Type | Content |
| --- | --- | --- |
| `bucket` | `INTEGER NOT NULL` | Start of the hour of `received_at`, Unix milliseconds UTC |
| `hostname` | `TEXT NOT NULL` | Hostname as in `messages.hostname` |
| `severity` | `INTEGER NOT NULL` | Severity as in `messages.severity`; `-1` if the message has none |
| `count` | `INTEGER NOT NULL` | Messages in this hour; equals `count(*)` of the matching messages |

Primary key `(bucket, hostname, severity)`, `WITHOUT ROWID`. Readers must treat `-1` as "no severity", e.g. errors are `severity BETWEEN 0 AND 3`.

Messages of the last 24 h per host, as the viewer counts them (full hours from the table, the started hour at the start of the window from `messages`):

```sql
SELECT hostname, sum(c) FROM (
  SELECT hostname, count AS c FROM message_stats_hourly WHERE bucket >= :first_full_hour
  UNION ALL
  SELECT hostname, count(*) FROM messages
   WHERE received_at >= :since AND received_at < :first_full_hour GROUP BY hostname
) GROUP BY hostname;
```

## Retention and Size

- `SYSLOG_DB_RETENTION_DAYS` (default 14, `0` = keep everything) deletes messages by `received_at`, at startup and daily at 00:45 local time, in batches of 5,000 rows so the receiver keeps running in between.
- Free pages are returned with `PRAGMA incremental_vacuum` (the database is created with `auto_vacuum = INCREMENTAL`).
- `hosts` keeps all hosts and their total counts.
- Size: roughly 400–500 bytes per message including indexes and the full-text index of versions up to 3 (measured on a Raspberry Pi 4: 175 MB for about 500,000 messages); smaller from version 4 on, to be measured. 100,000 messages per day ≈ 45 MB per day, ≈ 650 MB with 14 days retention. On a Raspberry Pi an SSD is recommended over an SD card.
- Measurements on a Raspberry Pi 4 (overview queries, retention rate, load profile) and notes for a later PostgreSQL / TimescaleDB discussion: [analysis/database-performance-2026-12.md](analysis/database-performance-2026-12.md).

## Monitoring

- `/health` check `database`: `fail` if the database is not open or the last batch failed, `degraded` if the last retention run failed.
- Metrics `phylax_syslog_db_*`: rows written, write errors, dropped rows, deleted rows, batch duration, pending rows, file size. See [monitoring.md](monitoring.md#database).

## Inspecting the Database

```bash
# Read-only shell (sqlite3 on the host, the volume must be readable)
sqlite3 -readonly volumes/data/syslog.db

sqlite> SELECT hostname, message_count, datetime(last_seen / 1000, 'unixepoch', 'localtime') FROM hosts ORDER BY last_seen DESC;
sqlite> SELECT datetime(received_at / 1000, 'unixepoch', 'localtime'), hostname, severity, message FROM messages ORDER BY id DESC LIMIT 20;
```

## Contract Fixture

`npm run fixture:db` writes `build/fixture/syslog.db` with a fixed set of 14 messages (all formats, all severities, multi-line, structured data, two days) using the real database writer of the service (`go run ./cmd/create-fixture-db` in `service/`). It is identical on every run and machine. The viewer tests read it, so a schema change that breaks the viewer fails CI. The messages are listed in `service/internal/fixture/fixture.go`.
