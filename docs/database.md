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
| `user_version` | `6` | Schema version = number of applied migrations |

- On start the service creates a new database or applies the missing migrations, each in its own transaction.
- It refuses a file with another `application_id` (or tables but no id) and a `user_version` newer than it supports. It does not modify such files.
- A reader checks both pragmas and must not interpret a database with an unknown version.
- Migrations are only ever added, never changed after a release. A change that breaks readers needs a new version and an updated viewer in the same release.

## Schema (version 6)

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

### `messages_fts`

FTS5 full-text index over `message`, `tag` and `hostname` with external content (`content='messages'`, `content_rowid='id'`), tokenizer `unicode61` (words, case-insensitive, accents folded). The triggers `messages_fts_insert` and `messages_fts_delete` keep it in sync; readers never write to it.

Query as the viewer does it, every word as a prefix:

```sql
SELECT m.*
FROM messages_fts
JOIN messages m ON m.id = messages_fts.rowid
WHERE messages_fts MATCH '"9FBF"* AND "link"*'
ORDER BY m.id DESC
LIMIT 100;
```

Substrings inside a word (`FBF` in `9FBF00`) are not found.

### `hosts`

One row per hostname, updated by the writer with every batch.

| Column | Type | Content |
| --- | --- | --- |
| `hostname` | `TEXT PRIMARY KEY` | Hostname as in `messages.hostname` |
| `sender` | `TEXT` | Last sender address |
| `first_seen` | `INTEGER NOT NULL` | First reception, Unix milliseconds UTC |
| `last_seen` | `INTEGER NOT NULL` | Last reception, Unix milliseconds UTC |
| `message_count` | `INTEGER NOT NULL` | Messages currently stored for this host |
| `last_severity` | `INTEGER` | Severity of the last message |

The writer increments `message_count` with each message batch. The
`messages_host_count_delete` trigger decrements it in the same transaction as
each message deletion, including retention and host deletion. Schema version 5
recalculates existing counts from `messages` once. Buffered messages are not
counted until they are written; other host metadata remains historical. If
messages have no corresponding host entry (possible with older host deletion),
the migration recreates it using the stored messages.

Notes on `message_count` and host deletion:

- There is no update trigger for `message_count`. The service never updates
  messages; the e2e seed (`viewer/e2e/seed`) only moves `received_at` and
  `timestamp`, which does not change the count. A future change that updates
  `messages.hostname` needs a trigger that moves the count, like
  `messages_stats_update` does for `message_stats_hourly`.
- *Remove host* deletes the entry only if no messages of the host are left. If
  the host sent new messages while its history was being deleted, the entry
  stays with the count of these messages and `first_seen` set to the oldest of
  them (`sender`, `last_seen` and `last_severity` already come from them).
- In that case the last step of *Remove host* still deletes all
  `message_stats_history` rows of the host from the last batch on, including the
  hours of the messages that arrived meanwhile. The daily chart misses these few
  messages, although they and the host entry remain.
- Migration 5 counts all messages per host once, in the transaction of the
  migration, while the service starts. The UDP receiver only starts after the
  database writer, so syslog messages sent during the migration are lost. With a
  few million messages on a Raspberry Pi 4 this takes some seconds up to a few
  tens of seconds; it happens once.

### `host_tags`

Messages per host and tag (version 6), so that a host running several services (e.g. `mosquitto` and `smart-irrigation` on `hadersdorf`) shows which of them still sends. Readers do not need a `GROUP BY hostname, tag` over `messages`, which is too expensive on a Raspberry Pi 4 for large hosts.

| Column | Type | Content |
| --- | --- | --- |
| `hostname` | `TEXT NOT NULL` | Hostname as in `messages.hostname` |
| `tag` | `TEXT NOT NULL` | Tag as in `messages.tag`; empty string for messages without tag (`messages.tag` is `NULL` there) |
| `first_seen` | `INTEGER NOT NULL` | Oldest stored message of this host and tag, Unix milliseconds UTC |
| `last_seen` | `INTEGER NOT NULL` | Newest message of this host and tag, Unix milliseconds UTC |
| `message_count` | `INTEGER NOT NULL` | Messages currently stored for this host and tag |

Primary key `(hostname, tag)`, `WITHOUT ROWID`. The column is called `hostname` like in all other tables.

- **Write path:** the writer aggregates each batch in memory and upserts one row per host and tag in the transaction of the batch (`message_count + n`, `first_seen = min`, `last_seen = max`).
- **Deletion:** the trigger `messages_host_tags_delete` subtracts every deleted message in the same transaction (retention, *Delete messages*, *Remove host*) and removes a row whose count drops to 0. A tag whose messages have all expired disappears; *Delete messages* and *Remove host* leave no row of the host, except for messages that arrived afterwards, whose rows start anew.
- **`first_seen` after deletions:** the retention run sets `first_seen` of rows older than the cutoff to the oldest remaining message of that host and tag; a cancelled host deletion (service shutdown) does the same for the host. The lookup walks the host's messages by `received_at` (index `messages_hostname_received_at_severity`) and stops at the first message with the tag.
- **Tag normalization:** done by the parser when the message is received, so `messages.tag` and `host_tags.tag` hold the same value. RFC 3164: the tag is the text before an optional `[pid]` and the `:` (`mosquitto[1234]:` → `mosquitto`); without `:` the message has no tag. RFC 5424: APP-NAME; the nil value `-` means no tag. Messages are not rewritten.
- **No update trigger.** The service never updates messages; the e2e seed (`viewer/e2e/seed`) shifts `first_seen` and `last_seen` itself, as it does for `hosts`.
- **Migration 6** fills the table once from the stored messages in one sequential pass, aggregated in memory (a `GROUP BY` would sort all messages), in the transaction of the migration. It logs `Host tags filled from stored messages` with `messages`, `hostTags` and `durationMs`. As with migration 5 the UDP receiver starts only afterwards, so syslog messages sent meanwhile are lost.

Example: services of a host, the silent ones last.

```sql
SELECT tag, message_count, datetime(last_seen / 1000, 'unixepoch', 'localtime')
  FROM host_tags WHERE hostname = 'hadersdorf' ORDER BY last_seen DESC;
```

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

### `message_stats_history`

Message counts per hour, host and severity like `message_stats_hourly` (version 4), but **independent of the message retention**: only the insert trigger `messages_stats_history_insert` writes it; there is deliberately no delete or update trigger, so deleting messages (retention, *Delete messages* of a host) does not change it. Its own retention `SYSLOG_STATS_RETENTION_DAYS` removes old buckets, and *Remove host* (`DELETE /api/hosts/{host}`) deletes all rows of that host explicitly, in batches along the primary key and, for the last rows, in one transaction with the `hosts` entry. It is the data source for counts over longer ranges than the messages cover, e.g. the messages per day of the last 31 days.

Columns, primary key and `-1` for "no severity" as in `message_stats_hourly`; `count` is the number of messages received in this hour, also when they have been deleted since.

The migration fills the table from `message_stats_hourly`, so the history starts with the messages still in the database at that time (at most `SYSLOG_DB_RETENTION_DAYS`) and grows from then on. It is not filled from the log files.

Buckets are UTC hours; readers group them into local days themselves. The viewer's messages per local day of the last 31 days (one extra day for the time zone offset, grouped in Go by the local date of each bucket, so the 23- and 25-hour days of the DST changes need no special case; days before `min(bucket)` are shown as "no data"):

```sql
SELECT bucket, sum(count),
       sum(CASE WHEN severity BETWEEN 0 AND 3 THEN count ELSE 0 END),
       sum(CASE WHEN severity = 4 THEN count ELSE 0 END)
  FROM message_stats_history
 WHERE bucket >= :start_of_first_day_utc_minus_one_day
 GROUP BY bucket;
```

## Retention and Size

- `SYSLOG_DB_RETENTION_DAYS` (default 14, `0` = keep everything) deletes messages by `received_at`, at startup and daily at 00:45 local time, in batches of 5,000 rows so the receiver keeps running in between.
- `SYSLOG_STATS_RETENTION_DAYS` (default 400, `0` = keep everything) deletes `message_stats_history` buckets whose hour ended before the cutoff, in the same run and also in batches of 5,000 rows. It runs also when the message retention is off. Shortening it later is possible, extending it does not bring back deleted counts. Size: at most hosts × severities × 24 × days rows, e.g. ≈ 1.9 million rows (60–80 MB) with 50 hosts sending 4 severities every hour for 400 days; in practice much less.
- Free pages are returned with `PRAGMA incremental_vacuum` (the database is created with `auto_vacuum = INCREMENTAL`).
- Every run logs one info line, also when nothing expired (`No expired messages` or `Deleted expired messages`, by the number of deleted messages), with `deleted`, `olderThan` (message retention on), `statsDeleted` and `statsOlderThan` (statistics retention on) and `durationMs` (including the vacuum).
- `hosts` keeps all hosts and their total counts.
- `host_tags` keeps only host and tag pairs with stored messages (see above).
- Size: roughly 400–500 bytes per message including indexes and full-text index. 100,000 messages per day ≈ 45 MB per day, ≈ 650 MB with 14 days retention. On a Raspberry Pi an SSD is recommended over an SD card.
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
sqlite> SELECT hostname, tag, message_count, datetime(last_seen / 1000, 'unixepoch', 'localtime') FROM host_tags ORDER BY hostname, last_seen DESC;
```

## Contract Fixture

`npm run fixture:db` writes `build/fixture/syslog.db` with a fixed set of 14 messages (all formats, all severities, multi-line, structured data, two days) using the real database writer of the service (`go run ./cmd/create-fixture-db` in `service/`). It is identical on every run and machine. The viewer tests read it, so a schema change that breaks the viewer fails CI. The messages are listed in `service/internal/fixture/fixture.go`.
