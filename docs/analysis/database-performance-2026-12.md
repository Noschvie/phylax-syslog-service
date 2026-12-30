# Database Performance Analysis – December 2026

**Date:** 2 December 2026
**System:** test system `hadersdorf` (Raspberry Pi 4, SSD over USB 3, Docker)
**Schema:** versions 2 and 3 resulted from this analysis ([database.md](../database.md))
**Purpose:** record of findings, measurements and decisions; input for a later discussion about PostgreSQL or TimescaleDB

---

## 1. Summary

- The overview of the viewer failed with `context deadline exceeded` (5 s query timeout) at about 500,000 messages per day.
- Cause: the overview read every message of the last 24 h three times per page. The pure-Go SQLite driver on a Raspberry Pi 4 with a CPU limit of 0.5 needed more than 5 s for that.
- Fix in two steps: covering indexes (schema version 2), then hourly statistics kept by triggers (schema version 3). The overview no longer depends on the message rate.
- The live view now keeps 100 rows and looks back over 200 messages on the first connection.
- The nightly retention was verified on the test system: deletion, triggers and logging work; about 9,000 rows per second on the Pi 4.
- The FTS5 full-text index stays: about 25 % of the database, but a search over 15 days would take about 22 s without it (section 4.4).
- No further change is needed at the current volume. Open points are listed in section 8.

## 2. Load Profile

Measured on `hadersdorf`, 2 December 2026:

| Figure | Value |
| --- | --- |
| Messages in 24 h | about 500,000–570,000 (≈ 6 per second on average) |
| Share of the busiest host | `poysbrunn` (KNX-to-MQTT forwarder, test operation): about 460,000 per day, 92 %, almost all severity 6 |
| Other hosts | about 40, mostly Tasmota devices, 250–4,000 messages per day each |
| Database size | 175 MB plus 7 MB WAL for about one day of messages |
| Expected size with 14 days retention | ≈ 7 million messages, ≈ 2.5 GB |

The database is in WAL mode. Readers (viewer) and the writer (service) do not block each other.

## 3. Symptom and Diagnosis

**Symptom:** the overview page showed *Message database not available – The overview could not be loaded: context deadline exceeded*. Viewer log: `overview query failed`.

**Diagnosis steps:**

| Step | Result | Conclusion |
| --- | --- | --- |
| `PRAGMA journal_mode` | `wal` | no reader lock by the writer |
| Single queries in the `sqlite3` CLI on the host | 0.015–0.2 s | queries are not slow in principle |
| Mount of the viewer | `rw`, same UID as the service | `-shm` access is not the problem |
| Container limits `cpus: 0.5`, `memory: 64M` → `1.0` / `256M` | overview loads after a few seconds | resource bound |
| `docker stats` while loading | CPU 99–100 % | CPU bound, not I/O bound |
| Code review of `Store.Overview()` | five queries, three of them over all messages of the last 24 h | root cause |

**Root cause:** the 24 h figures, the hourly chart and the top hosts each needed `received_at`, `severity` and `hostname`. No index covered all three, so every query read about 500,000 table rows including the message text. Two factors made this worse in the container:

- `modernc.org/sqlite` (pure Go, transpiled C) is noticeably slower than the C library of the `sqlite3` CLI, especially on arm64.
- The CPU limit of 0.5 halves the available time again.

## 4. Measurements

All times are from the `sqlite3` CLI on the host unless stated otherwise.

### 4.1 Covering indexes (schema version 2)

On `hadersdorf`, about 500,000 messages in 24 h:

| Query | Before | After |
| --- | --- | --- |
| 24 h count and error count | 0.42 s | 0.15–0.17 s |
| Top hosts (`GROUP BY hostname`) | 0.70 s | 0.27 s (only after extending the host index) |

- `ANALYZE` alone did not change the plan for the top hosts: the planner kept `messages_hostname_received_at` because it avoids sorting, and then read the table rows.
- Result in the container: with 0.5 CPU the overview still timed out; with 1.0 CPU it took a few seconds at 100 % CPU.

### 4.2 Hourly statistics (schema version 3)

Synthetic database with 500,000 messages and a similar host distribution (x86 VM, SQLite 3.53):

| | Before (version 2) | After (version 3) |
| --- | --- | --- |
| Overview queries in total | 0.21 s | 0.006 s |
| Migration including backfill | – | 0.4 s |

- Results were identical to the old queries (counts, errors, hourly buckets, top hosts, total, oldest and newest).
- The hourly counts matched `count(*)` of the messages after backfill, inserts, retention deletes and updates.
- On `hadersdorf` after deployment: `user_version` 3, `sum(count)` of `message_stats_hourly` equals `count(*)` of `messages`.

### 4.3 Retention

Test on `hadersdorf` with `SYSLOG_DB_RETENTION_DAYS=1` (service restart, retention at startup):

| Figure | Value |
| --- | --- |
| Deleted messages | 15,959 |
| Duration | about 1.7 s (log timestamps from start to `Deleted expired messages`) |
| Rate | ≈ 9,000 rows per second including FTS and statistics triggers |
| After the run | `count(*)` = `sum(count)` = 567,714; no rows with `count <= 0`; oldest message exactly 24 h old |

Projection for the nightly run at about 560,000 messages per day: about one minute.

### 4.4 Space per Table and Full-Text Search

On `hadersdorf`, 3 December 2026, schema version 3, about 570,000 messages (one day). Space from `dbstat`:

| Object | MB | Share |
| --- | ---: | ---: |
| `messages` (table) | 113.0 | 54 % |
| `messages_fts_data` | 46.4 | 22 % |
| `messages_received_at_severity_hostname` | 15.8 | 8 % |
| `messages_hostname_received_at_severity` | 15.7 | 8 % |
| `messages_severity_received_at` | 10.8 | 5 % |
| `messages_fts_docsize` | 6.7 | 3 % |
| `message_stats_hourly`, `hosts`, others | < 0.1 | 0 % |
| **Total** | **208.4** | |

The full-text index (`messages_fts_*`) takes 53 MB, about 25 % of the database.

Search for a rare word (`panic`, no hit), `sqlite3` CLI:

| Query | Time |
| --- | ---: |
| FTS5: `messages_fts MATCH '"panic"*'` | 0.002 s |
| Without index: `instr(lower(message …), 'panic') > 0` over all messages | 1.485 s |
| Without index, projected to 15 days (≈ 7.5 million messages) | ≈ 22 s, more in the viewer (pure-Go driver) |

**Decision (3 December 2026): the FTS5 index stays.** For a quarter of the space the search is about a thousand times faster; without the index a search over 15 days on the Raspberry Pi 4 would exceed the 5 s query timeout of the viewer. A prepared change that dropped the index (schema version 4, branch `feature/remove-fts`) was not merged.

Option for later, if space becomes tight: rebuild the index with `detail=none` (no word positions) and `columnsize=0` (no `messages_fts_docsize`). The viewer's search (single words as prefixes, combined with AND) keeps working; phrase and NEAR queries, which the viewer does not offer, would no longer be possible. Expected saving: a part of the 53 MB per day, to be measured.

## 5. Changes Made

| Change | Where | PR branch |
| --- | --- | --- |
| Covering indexes `messages_received_at_severity_hostname` and `messages_hostname_received_at_severity`; the old `messages_received_at` and `messages_hostname_received_at` are removed (schema version 2) | `service/internal/database/writer.go` | `fix/overview-covering-indexes` |
| Table `message_stats_hourly` (messages per hour, host and severity) with insert, delete and update triggers and backfill (schema version 3); the triggers remove rows whose count drops to 0 | `service/internal/database/writer.go` | `fix/overview-hourly-stats` |
| `Store.Overview()` reads counts, chart, top hosts and total from `message_stats_hourly`; only the started hour at the start of the 24 h window is counted from `messages`; oldest and newest are single index lookups | `viewer/internal/store/queries.go` | `fix/overview-hourly-stats` |
| Live view keeps 100 rows instead of 500 (`liveMaxRows`, `data-live-max`) | `viewer/internal/web/views.go`, `static/app.js` | `feature/viewer-live-max-rows` |
| First live connection looks back over 200 instead of 1,000 messages (`liveBackfill`) | `viewer/internal/web/web.go` | `feature/viewer-live-max-rows` |
| Message list walks by id over at most 20,000 ids (`walkRows`) before SQLite chooses the plan; for a host above `indexThreshold` SQLite had sorted all matches | `viewer/internal/store/queries.go` | `fix/viewer-message-list-dense-host` |

Viewer and service must be updated together; the viewer accepts only the schema version of its own release.

## 6. Retention Behaviour

How the retention works today (`Writer.cleanup()`):

- Runs at service start and daily at 00:45 local time.
- Deletes messages with `received_at` older than `SYSLOG_DB_RETENTION_DAYS` in batches of 5,000 rows. Each batch holds the write lock for about 0.5 s on the Pi 4.
- Received messages wait in the writer's memory buffer (up to 100,000 rows) during a batch. Nothing is lost; they reach the database at most about half a second later.
- WAL mode: the viewer keeps reading while the retention deletes.
- The FTS trigger (`messages_fts_delete`) and the statistics trigger (`messages_stats_delete`) fire for every deleted row.
- Afterwards `PRAGMA incremental_vacuum` returns free pages.

**Observability:**

- Log `INFO "Deleted expired messages"` with `deleted` and `olderThan`, only when rows were deleted.
- Log `ERROR "Failed to delete old messages"` on failure; `/health` then reports `degraded`.
- Metric `phylax_syslog_db_rows_deleted_total`.
- `RowsAffected()` of the driver was verified to report the deleted rows correctly (section 4.3).
- Not logged today: runs without deletions, number of batches, duration. Optional improvement, not needed for operation.

## 7. Options Considered and Not Taken

| Option | Assessment |
| --- | --- |
| Raise the viewer limits permanently (1 CPU, 256 MB) | Works, but the overview still scales with the message rate. Kept only as an interim measure until version 3. |
| Cache the overview in the viewer (e.g. 60 s, background refresh) | Hides the cost instead of removing it; the first call after a restart stays slow. Unnecessary after version 3. |
| `ANALYZE` / `PRAGMA optimize` | Did not change the plan for the top hosts. Not needed after version 3. |
| Hourly instead of daily retention | Database peak about 7 % smaller with 14 days retention, load spread evenly. Not needed: the batched nightly run takes about one minute and does not block reception. Becomes relevant only at many times the current volume; the better lever then is a short pause between batches. Change if needed: schedule in `retentionLoop` from daily to hourly. |
| Ingest filter per host (e.g. `SYSLOG_DB_EXCLUDE_HOSTS`: log files only, not the database) | Not implemented. Sensible if a chatty source such as the forwarder stays permanently. |
| Throttle the forwarder at the source (send only warnings and errors) | Most effective lever on volume; outside this project. |

## 8. Open Points

- **Volume:** `poysbrunn` produces 92 % of all messages. With 14 days retention the database grows to about 2.5 GB. Decide whether the forwarder stays at this level or is throttled.
- **Hardware:** the Raspberry Pi 4 is a realistic lower bound. With the hourly statistics the overview is no longer an issue. Remaining candidates for slowness at 5–7 million rows: full-text search with frequent terms and filters in the message list. A VM on a mini PC would give considerably more headroom, mainly for search.
- **Viewer limits:** check that the overview loads with the original limits (`cpus: 0.5`, `memory: 64M`) after version 3.
- **Retention logging:** optionally log every run with cutoff, deleted rows, batches and duration.

## 9. Notes for a Later PostgreSQL / TimescaleDB Discussion

Not a decision, only what this analysis showed to be relevant:

| Today (SQLite) | Counterpart to evaluate |
| --- | --- |
| `message_stats_hourly`, kept by triggers | TimescaleDB continuous aggregate over `messages` (hour, host, severity), or a trigger-maintained table as today |
| Retention by `DELETE` in batches, then `incremental_vacuum`; the delete triggers run per row | `drop_chunks` on a hypertable partitioned by `received_at`: whole chunks are dropped without per-row work; aggregates need their own retention policy |
| FTS5 with external content and triggers | `tsvector` column with GIN index, or `pg_trgm` for prefix and substring search |
| Covering indexes on `received_at`, `severity`, `hostname` | Same idea with `INCLUDE` columns; on a hypertable per chunk |
| One file, WAL, no server, read-only viewer via `mode=ro` | Separate database container, connection pool, roles for writer and reader |
| Contract = schema version in `user_version`, checked by the viewer | Contract would need its own version table and migration tool |
| Pure-Go driver, no CGO, distroless images | `pgx` (pure Go) fits the same image model |

Questions for the discussion, with the answers given on 2 December 2026:

| Question | Answer |
| --- | --- |
| Which volume and retention are the target? | 500,000 messages per day, 15 days kept |
| Is the Raspberry Pi 4 still the target platform? | Not for the PostgreSQL server variant |
| Is full-text search a core function? | No |
| Should the log files stay the long-term archive, with the database only as a short-term index? | Possibly drop the log files and add an export-to-file function instead |

Consequences to work out in the discussion:

- **Size:** 500,000 × 15 ≈ 7.5 million messages in the database at any time; about 2.5–3 GB in SQLite today, of which the FTS index is a considerable part.
- **Full-text search:** not a core function, but an index is still needed at this volume: without one a search over 15 days takes about 22 s on the Raspberry Pi 4 (section 4.4). In SQLite the FTS5 index stays (about 25 % of the database). In PostgreSQL a `tsvector` column with GIN index, or `pg_trgm` for substring search, would take its place.
- **Platform:** the PostgreSQL variant runs on a VM on the mini PC, not on the Raspberry Pi 4. The Pi 4 remains possible for the SQLite variant.
- **TimescaleDB fit:** hypertable on `received_at` with daily chunks; retention = `drop_chunks` after 15 days (no per-row deletes, no vacuum); hourly continuous aggregate per host and severity replaces `message_stats_hourly`; compression of chunks older than a day or two reduces size considerably.
- **Database as the only store:** without log files the database holds the only copy. Needed then: backups, a plan for database outages (writer buffer size, behaviour when the buffer is full), and the export function (time range, host, severity; format to be defined, e.g. RFC 5424 lines or JSON Lines). The log files today are also a fallback when the database is not available; dropping them removes that.
