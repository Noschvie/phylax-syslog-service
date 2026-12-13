// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package database

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/message"
	"github.com/noschvie/phylax-syslog-service/internal/metrics"
	"github.com/noschvie/phylax-syslog-service/internal/schedule"

	// Pure-Go SQLite driver (same as the viewer): works with CGO_ENABLED=0
	// and includes FTS5.
	_ "modernc.org/sqlite"
)

const (
	ApplicationID      = 0x50484c58 // "PHLX" as 32-bit integer
	SchemaVersion      = 6
	MaxPendingRows     = 100000
	RetentionBatchSize = 5000

	// Daily retention at 00:45 local time, after the file retention (00:30)
	retentionHour   = 0
	retentionMinute = 45
)

var dayMs = 24 * time.Hour

// Writer buffers messages and periodically flushes them to SQLite database.
type Writer struct {
	config             *config.Config
	dbPath             string
	db                 *sql.DB
	logger             *logging.Logger
	pending            []MessageRow
	flushInterval      time.Duration
	flushTicker        *time.Ticker
	retentionDays      int
	statsRetentionDays int // message_stats_history
	mu                 sync.Mutex
	flushMu            sync.Mutex // one flush at a time
	ctx                context.Context
	cancel             context.CancelFunc
	isCleaning         bool
	lastWriteAt        *time.Time
	lastWriteError     *ErrorRecord
	lastRetentionRunAt *time.Time
	lastRetentionError *ErrorRecord
	wg                 sync.WaitGroup
}

// MessageRow represents a row to be inserted into the messages table
type MessageRow struct {
	ReceivedAt     int64
	Timestamp      int64
	Sender         *string
	Hostname       string
	Facility       *int
	Severity       *int
	Tag            *string
	Message        string
	Format         string
	StructuredData *string
}

// HostRow represents aggregated data for the hosts table
type HostRow struct {
	Hostname     string
	Sender       *string
	FirstSeen    int64
	LastSeen     int64
	Count        int
	LastSeverity *int
}

// hostTagKey identifies a host_tags row; Tag is "" for messages without tag.
type hostTagKey struct {
	Hostname string
	Tag      string
}

// hostTagRow aggregates the messages of one host and tag in a batch.
type hostTagRow struct {
	FirstSeen int64
	LastSeen  int64
	Count     int
}

// ErrorRecord tracks the last error
type ErrorRecord struct {
	At      time.Time
	Message string
}

// New creates a new database writer
func New(cfg *config.Config, log *logging.Logger) *Writer {
	ctx, cancel := context.WithCancel(context.Background())
	return &Writer{
		config:             cfg,
		dbPath:             cfg.SyslogDBPath,
		logger:             log,
		pending:            make([]MessageRow, 0, 1000),
		flushInterval:      time.Duration(cfg.SyslogDBFlushInterval) * time.Millisecond,
		retentionDays:      cfg.SyslogDBRetentionDays,
		statsRetentionDays: cfg.SyslogStatsRetentionDays,
		ctx:                ctx,
		cancel:             cancel,
	}
}

// Start opens the database and starts the flush and retention timers
func (w *Writer) Start() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if err := os.MkdirAll(filepath.Dir(w.dbPath), 0755); err != nil {
		return fmt.Errorf("failed to create database directory: %w", err)
	}

	// Pragmas in the DSN apply to every connection the pool opens.
	// auto_vacuum must be set before the first table is created.
	dsn := (&url.URL{
		Scheme: "file",
		Opaque: w.dbPath,
		RawQuery: url.Values{
			"mode": {"rwc"},
			"_pragma": {
				"busy_timeout(5000)",
				"auto_vacuum(INCREMENTAL)",
				"journal_mode(WAL)",
				"synchronous(NORMAL)",
			},
		}.Encode(),
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return fmt.Errorf("failed to open database: %w", err)
	}
	// One writer connection: BEGIN/COMMIT in migrate() and the flush
	// transactions must run on the same connection, and SQLite allows only
	// one writer anyway.
	db.SetMaxOpenConns(1)

	w.db = db

	// Migrate schema
	from, to, err := w.migrate()
	if err != nil {
		db.Close()
		w.db = nil
		return fmt.Errorf("migration failed: %w", err)
	}

	if from != to {
		if from == 0 {
			w.logger.Info("Database created", "from", from, "to", to)
		} else {
			w.logger.Info("Database schema migrated", "from", from, "to", to)
		}
	}

	// Start flush timer
	w.flushTicker = time.NewTicker(w.flushInterval)
	w.wg.Add(1)
	go w.flushLoop()

	// Retention at startup and daily at 00:45 local time
	if w.retentionDays > 0 || w.statsRetentionDays > 0 {
		w.wg.Add(1)
		go w.retentionLoop()
	}

	w.logger.Info("Database writer started",
		"path", w.dbPath,
		"schemaVersion", SchemaVersion,
		"flushInterval", w.flushInterval.String(),
		"retentionDays", w.retentionDays,
		"statsRetentionDays", w.statsRetentionDays)

	return nil
}

// Add buffers a message for the next flush
func (w *Writer) Add(m *message.Message) {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.db == nil {
		return
	}

	// Copies, so the row does not point into the message; no tag is NULL
	facility, severity := m.Facility, m.Level
	var tag *string
	if m.Tag != "" {
		t := m.Tag
		tag = &t
	}

	w.pending = append(w.pending, MessageRow{
		ReceivedAt:     m.ReceptionTime.UnixMilli(),
		Timestamp:      m.Timestamp.UnixMilli(),
		Sender:         m.SenderAddress,
		Hostname:       m.Hostname,
		Facility:       &facility,
		Severity:       &severity,
		Tag:            tag,
		Message:        m.Content,
		Format:         m.Format,
		StructuredData: m.StructuredData,
	})
	if len(w.pending) > MaxPendingRows {
		dropped := len(w.pending) - MaxPendingRows
		w.pending = append([]MessageRow(nil), w.pending[dropped:]...)
		metrics.DBRowsDropped.Add(float64(dropped))
		w.logger.Error(fmt.Sprintf("Database buffer full, dropped %d oldest messages", dropped))
	}
}

// Flush writes all pending messages in one transaction
func (w *Writer) Flush() (int, error) {
	w.flushMu.Lock()
	defer w.flushMu.Unlock()

	w.mu.Lock()
	db := w.db
	rows := w.pending
	// New backing array: Add() must not overwrite rows while they are written
	w.pending = make([]MessageRow, 0, cap(rows))
	w.mu.Unlock()

	if len(rows) == 0 || db == nil {
		return 0, nil
	}

	start := time.Now()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		metrics.DBWriteErrors.Inc()
		w.recordError(&w.lastWriteError, err)
		w.restoreRows(rows)
		w.logger.Error("Failed to begin transaction", "err", err)
		return 0, err
	}

	hosts := make(map[string]*HostRow)
	tags := make(map[hostTagKey]*hostTagRow)
	for _, row := range rows {
		if _, err := tx.Exec(
			`INSERT INTO messages
			   (received_at, timestamp, sender, hostname, facility, severity, tag, message, format, structured_data)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.ReceivedAt, row.Timestamp, row.Sender, row.Hostname, row.Facility, row.Severity,
			row.Tag, row.Message, row.Format, row.StructuredData); err != nil {
			tx.Rollback()
			metrics.DBWriteErrors.Inc()
			w.recordError(&w.lastWriteError, err)
			w.restoreRows(rows)
			w.logger.Error("Failed to insert message", "err", err)
			return 0, err
		}

		host := hosts[row.Hostname]
		if host != nil {
			host.Sender = row.Sender
			host.LastSeen = row.ReceivedAt
			host.Count++
			host.LastSeverity = row.Severity
		} else {
			hosts[row.Hostname] = &HostRow{
				Hostname:     row.Hostname,
				Sender:       row.Sender,
				FirstSeen:    row.ReceivedAt,
				LastSeen:     row.ReceivedAt,
				Count:        1,
				LastSeverity: row.Severity,
			}
		}

		key := hostTagKey{Hostname: row.Hostname}
		if row.Tag != nil {
			key.Tag = *row.Tag
		}
		if tag := tags[key]; tag != nil {
			tag.FirstSeen = min(tag.FirstSeen, row.ReceivedAt)
			tag.LastSeen = max(tag.LastSeen, row.ReceivedAt)
			tag.Count++
		} else {
			tags[key] = &hostTagRow{FirstSeen: row.ReceivedAt, LastSeen: row.ReceivedAt, Count: 1}
		}
	}

	for _, host := range hosts {
		if _, err := tx.Exec(
			`INSERT INTO hosts (hostname, sender, first_seen, last_seen, message_count, last_severity)
			 VALUES (?, ?, ?, ?, ?, ?)
			 ON CONFLICT (hostname) DO UPDATE SET
			   sender        = excluded.sender,
			   last_seen     = max(last_seen, excluded.last_seen),
			   message_count = message_count + excluded.message_count,
			   last_severity = excluded.last_severity`,
			host.Hostname, host.Sender, host.FirstSeen, host.LastSeen, host.Count, host.LastSeverity); err != nil {
			tx.Rollback()
			metrics.DBWriteErrors.Inc()
			w.recordError(&w.lastWriteError, err)
			w.restoreRows(rows)
			w.logger.Error("Failed to upsert host", "err", err)
			return 0, err
		}
	}

	for key, tag := range tags {
		if _, err := tx.Exec(
			`INSERT INTO host_tags (hostname, tag, first_seen, last_seen, message_count)
			 VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT (hostname, tag) DO UPDATE SET
			   first_seen    = min(first_seen, excluded.first_seen),
			   last_seen     = max(last_seen, excluded.last_seen),
			   message_count = message_count + excluded.message_count`,
			key.Hostname, key.Tag, tag.FirstSeen, tag.LastSeen, tag.Count); err != nil {
			tx.Rollback()
			metrics.DBWriteErrors.Inc()
			w.recordError(&w.lastWriteError, err)
			w.restoreRows(rows)
			w.logger.Error("Failed to upsert host tag", "err", err)
			return 0, err
		}
	}

	if err := tx.Commit(); err != nil {
		metrics.DBWriteErrors.Inc()
		w.recordError(&w.lastWriteError, err)
		w.restoreRows(rows)
		w.logger.Error("Failed to commit transaction", "err", err)
		return 0, err
	}

	w.mu.Lock()
	now := time.Now()
	w.lastWriteAt = &now
	w.lastWriteError = nil
	w.mu.Unlock()

	duration := time.Since(start).Seconds()
	metrics.DBBatchDuration.Observe(duration)
	metrics.DBRowsWritten.Add(float64(len(rows)))
	w.logger.Debug("Flushed messages to database",
		"count", len(rows),
		"durationSeconds", duration)

	return len(rows), nil
}

// Stop stops timers and closes the database
func (w *Writer) Stop() error {
	w.cancel()

	if w.flushTicker != nil {
		w.flushTicker.Stop()
	}

	// Wait for the loops, then write what is left
	w.wg.Wait()

	if _, err := w.Flush(); err != nil {
		w.logger.Warn("Final database flush failed", "err", err)
	}

	w.mu.Lock()
	db := w.db
	w.db = nil
	w.mu.Unlock()

	if db == nil {
		return nil
	}

	if _, err := db.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		w.logger.Warn("WAL checkpoint failed", "err", err)
	}
	if err := db.Close(); err != nil {
		return err
	}

	w.logger.Info("Database writer stopped")
	return nil
}

// GetStatus returns the current status
func (w *Writer) GetStatus() map[string]any {
	w.mu.Lock()
	defer w.mu.Unlock()

	var sizeBytes int64
	info, err := os.Stat(w.dbPath)
	if err == nil {
		sizeBytes = info.Size()
	}

	status := map[string]any{
		"path":          w.dbPath,
		"isOpen":        w.db != nil,
		"schemaVersion": SchemaVersion,
		"pendingRows":   len(w.pending),
		"sizeBytes":     sizeBytes,
	}

	if w.lastWriteAt != nil {
		status["lastWriteAt"] = w.lastWriteAt
	}

	if w.lastWriteError != nil {
		status["lastWriteError"] = w.lastWriteError
	}

	return status
}

// Private methods

// migrate brings the schema up to date
func (w *Writer) migrate() (int, int, error) {
	conn, err := w.db.Conn(context.Background())
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close()

	var appID, version int
	if err := conn.QueryRowContext(context.Background(), "PRAGMA application_id").Scan(&appID); err != nil {
		return 0, 0, err
	}
	if err := conn.QueryRowContext(context.Background(), "PRAGMA user_version").Scan(&version); err != nil {
		return 0, 0, err
	}

	var objectCount int
	if err := conn.QueryRowContext(context.Background(), "SELECT count(*) FROM sqlite_schema").Scan(&objectCount); err != nil {
		return 0, 0, err
	}

	isNew := appID == 0 && version == 0 && objectCount == 0

	if !isNew && appID != ApplicationID {
		return version, version, fmt.Errorf("database is not a Phylax message store (application_id %d)", appID)
	}

	if version > SchemaVersion {
		return version, version, fmt.Errorf("database schema version %d is newer than supported (%d)", version, SchemaVersion)
	}

	from := version

	for v := version + 1; v <= SchemaVersion; v++ {
		if _, err := conn.ExecContext(context.Background(), "BEGIN IMMEDIATE"); err != nil {
			return from, SchemaVersion, err
		}

		schema := w.getMigration(v)
		if _, err := conn.ExecContext(context.Background(), schema); err != nil {
			conn.ExecContext(context.Background(), "ROLLBACK")
			return from, SchemaVersion, fmt.Errorf("migration to schema version %d failed: %w", v, err)
		}
		if v == 6 && !isNew {
			if err := w.backfillHostTags(context.Background(), conn); err != nil {
				conn.ExecContext(context.Background(), "ROLLBACK")
				return from, SchemaVersion, fmt.Errorf("migration to schema version %d failed: %w", v, err)
			}
		}

		if _, err := conn.ExecContext(context.Background(), fmt.Sprintf("PRAGMA user_version = %d", v)); err != nil {
			conn.ExecContext(context.Background(), "ROLLBACK")
			return from, SchemaVersion, err
		}

		if isNew && v == 1 {
			if _, err := conn.ExecContext(context.Background(), fmt.Sprintf("PRAGMA application_id = %d", ApplicationID)); err != nil {
				conn.ExecContext(context.Background(), "ROLLBACK")
				return from, SchemaVersion, err
			}
		}

		if _, err := conn.ExecContext(context.Background(), "COMMIT"); err != nil {
			return from, SchemaVersion, err
		}
	}

	return from, SchemaVersion, nil
}

// getMigration returns the SQL for a specific schema version
func (w *Writer) getMigration(version int) string {
	if version == 1 {
		return `
CREATE TABLE messages (
  id              INTEGER PRIMARY KEY,
  received_at     INTEGER NOT NULL,
  timestamp       INTEGER NOT NULL,
  sender          TEXT,
  hostname        TEXT    NOT NULL,
  facility        INTEGER,
  severity        INTEGER,
  tag             TEXT,
  message         TEXT    NOT NULL,
  format          TEXT    NOT NULL,
  structured_data TEXT
);

CREATE INDEX messages_received_at ON messages (received_at);
CREATE INDEX messages_hostname_received_at ON messages (hostname, received_at);
CREATE INDEX messages_severity_received_at ON messages (severity, received_at);

CREATE VIRTUAL TABLE messages_fts USING fts5 (
  message, tag, hostname,
  content = 'messages',
  content_rowid = 'id',
  tokenize = 'unicode61'
);

CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
  INSERT INTO messages_fts (rowid, message, tag, hostname)
  VALUES (new.id, new.message, new.tag, new.hostname);
END;

CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
  INSERT INTO messages_fts (messages_fts, rowid, message, tag, hostname)
  VALUES ('delete', old.id, old.message, old.tag, old.hostname);
END;

CREATE TABLE hosts (
  hostname      TEXT PRIMARY KEY,
  sender        TEXT,
  first_seen    INTEGER NOT NULL,
  last_seen     INTEGER NOT NULL,
  message_count INTEGER NOT NULL,
  last_severity INTEGER
) WITHOUT ROWID;
`
	}
	if version == 2 {
		// Covering indexes for the overview: count, error count, hourly
		// buckets and top hosts of the last 24 h read only index pages.
		// The new indexes start with the columns of the replaced ones.
		// IF [NOT] EXISTS: the indexes may have been created by hand.
		return `
CREATE INDEX IF NOT EXISTS messages_received_at_severity_hostname
  ON messages (received_at, severity, hostname);
CREATE INDEX IF NOT EXISTS messages_hostname_received_at_severity
  ON messages (hostname, received_at, severity);
DROP INDEX IF EXISTS messages_received_at;
DROP INDEX IF EXISTS messages_hostname_received_at;
`
	}
	if version == 3 {
		// Hourly counts per host and severity for the overview, kept by
		// triggers, so that the overview does not read the messages of the
		// last 24 h. A row whose count drops to 0 is removed by the trigger.
		// The update trigger keeps the counts right when messages are
		// moved (e2e seed); the service itself never updates messages.
		return `
CREATE TABLE message_stats_hourly (
  bucket   INTEGER NOT NULL,
  hostname TEXT    NOT NULL,
  severity INTEGER NOT NULL,
  count    INTEGER NOT NULL,
  PRIMARY KEY (bucket, hostname, severity)
) WITHOUT ROWID;

CREATE TRIGGER messages_stats_insert AFTER INSERT ON messages BEGIN
  INSERT INTO message_stats_hourly (bucket, hostname, severity, count)
  VALUES (new.received_at - new.received_at % 3600000, new.hostname, coalesce(new.severity, -1), 1)
  ON CONFLICT (bucket, hostname, severity) DO UPDATE SET count = count + 1;
END;

CREATE TRIGGER messages_stats_delete AFTER DELETE ON messages BEGIN
  UPDATE message_stats_hourly SET count = count - 1
   WHERE bucket = old.received_at - old.received_at % 3600000
     AND hostname = old.hostname
     AND severity = coalesce(old.severity, -1);
  DELETE FROM message_stats_hourly
   WHERE bucket = old.received_at - old.received_at % 3600000
     AND hostname = old.hostname
     AND severity = coalesce(old.severity, -1)
     AND count <= 0;
END;

CREATE TRIGGER messages_stats_update AFTER UPDATE OF received_at, hostname, severity ON messages BEGIN
  UPDATE message_stats_hourly SET count = count - 1
   WHERE bucket = old.received_at - old.received_at % 3600000
     AND hostname = old.hostname
     AND severity = coalesce(old.severity, -1);
  DELETE FROM message_stats_hourly
   WHERE bucket = old.received_at - old.received_at % 3600000
     AND hostname = old.hostname
     AND severity = coalesce(old.severity, -1)
     AND count <= 0;
  INSERT INTO message_stats_hourly (bucket, hostname, severity, count)
  VALUES (new.received_at - new.received_at % 3600000, new.hostname, coalesce(new.severity, -1), 1)
  ON CONFLICT (bucket, hostname, severity) DO UPDATE SET count = count + 1;
END;

INSERT INTO message_stats_hourly (bucket, hostname, severity, count)
SELECT received_at - received_at % 3600000, hostname, coalesce(severity, -1), count(*)
  FROM messages
 GROUP BY 1, 2, 3;
`
	}
	if version == 4 {
		// Hourly counts per host and severity like message_stats_hourly, but
		// independent of the message retention: only an insert trigger,
		// deliberately no delete or update trigger. Old buckets are deleted
		// by the retention run after SYSLOG_STATS_RETENTION_DAYS. The history
		// starts with what message_stats_hourly still holds.
		// IF NOT EXISTS and DO NOTHING: running it again changes nothing.
		return `
CREATE TABLE IF NOT EXISTS message_stats_history (
  bucket   INTEGER NOT NULL,
  hostname TEXT    NOT NULL,
  severity INTEGER NOT NULL,
  count    INTEGER NOT NULL,
  PRIMARY KEY (bucket, hostname, severity)
) WITHOUT ROWID;

CREATE TRIGGER IF NOT EXISTS messages_stats_history_insert AFTER INSERT ON messages BEGIN
  INSERT INTO message_stats_history (bucket, hostname, severity, count)
  VALUES (new.received_at - new.received_at % 3600000, new.hostname, coalesce(new.severity, -1), 1)
  ON CONFLICT (bucket, hostname, severity) DO UPDATE SET count = count + 1;
END;

INSERT INTO message_stats_history (bucket, hostname, severity, count)
SELECT bucket, hostname, severity, count
  FROM message_stats_hourly
 WHERE true
ON CONFLICT (bucket, hostname, severity) DO NOTHING;
`
	}
	if version == 5 {
		return `
INSERT INTO hosts (hostname, sender, first_seen, last_seen, message_count, last_severity)
SELECT grouped.hostname, last.sender, grouped.first_seen, grouped.last_seen,
       grouped.message_count, last.severity
FROM (
  SELECT hostname, min(received_at) AS first_seen, max(received_at) AS last_seen,
         count(*) AS message_count, max(id) AS last_id
  FROM messages
  WHERE hostname NOT IN (SELECT hostname FROM hosts)
  GROUP BY hostname
) AS grouped
JOIN messages AS last ON last.id = grouped.last_id;

UPDATE hosts SET message_count =
  (SELECT count(*) FROM messages WHERE hostname = hosts.hostname);

CREATE TRIGGER messages_host_count_delete AFTER DELETE ON messages BEGIN
  UPDATE hosts SET message_count = message_count - 1 WHERE hostname = old.hostname;
END;
`
	}
	if version == 6 {
		// Messages per host and tag; the tag is "" for messages without tag.
		// The writer adds each batch (one upsert per host and tag); the delete
		// trigger subtracts every deleted message in the same transaction
		// (retention, Delete messages, Remove host) and removes a row whose
		// count drops to 0. The migration fills the table in Go
		// (backfillHostTags): a GROUP BY over messages would sort all rows.
		return `
CREATE TABLE host_tags (
  hostname      TEXT    NOT NULL,
  tag           TEXT    NOT NULL,
  first_seen    INTEGER NOT NULL,
  last_seen     INTEGER NOT NULL,
  message_count INTEGER NOT NULL,
  PRIMARY KEY (hostname, tag)
) WITHOUT ROWID;

CREATE TRIGGER messages_host_tags_delete AFTER DELETE ON messages BEGIN
  UPDATE host_tags SET message_count = message_count - 1
   WHERE hostname = old.hostname AND tag = coalesce(old.tag, '');
  DELETE FROM host_tags
   WHERE hostname = old.hostname AND tag = coalesce(old.tag, '') AND message_count <= 0;
END;
`
	}
	return ""
}

// backfillHostTags fills host_tags from the stored messages in one sequential
// pass over the table, aggregating in memory (one entry per host and tag), so
// that the migration does not sort all messages for a GROUP BY. It runs in the
// transaction of the migration and logs its duration.
func (w *Writer) backfillHostTags(ctx context.Context, conn *sql.Conn) error {
	start := time.Now()
	rows, err := conn.QueryContext(ctx,
		`SELECT hostname, coalesce(tag, ''), received_at FROM messages NOT INDEXED`)
	if err != nil {
		return err
	}
	tags := make(map[hostTagKey]*hostTagRow)
	scanned := 0
	for rows.Next() {
		var key hostTagKey
		var receivedAt int64
		if err := rows.Scan(&key.Hostname, &key.Tag, &receivedAt); err != nil {
			rows.Close()
			return err
		}
		scanned++
		if tag := tags[key]; tag != nil {
			tag.FirstSeen = min(tag.FirstSeen, receivedAt)
			tag.LastSeen = max(tag.LastSeen, receivedAt)
			tag.Count++
		} else {
			tags[key] = &hostTagRow{FirstSeen: receivedAt, LastSeen: receivedAt, Count: 1}
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for key, tag := range tags {
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO host_tags (hostname, tag, first_seen, last_seen, message_count) VALUES (?, ?, ?, ?, ?)`,
			key.Hostname, key.Tag, tag.FirstSeen, tag.LastSeen, tag.Count); err != nil {
			return err
		}
	}
	w.logger.Info("Host tags filled from stored messages",
		"messages", scanned,
		"hostTags", len(tags),
		"durationMs", durationMs(time.Since(start)))
	return nil
}

// refreshHostTagsFirstSeen sets first_seen of the host_tags rows selected by
// where (with args) to the oldest stored message of that host and tag, after
// older messages were deleted. The subquery walks the host's messages in the
// order of received_at (index messages_hostname_received_at_severity) from
// since on and stops at the first message with the tag. A row without stored
// messages keeps its value; the delete trigger has removed such rows anyway.
func refreshHostTagsFirstSeen(ctx context.Context, db *sql.DB, since int64, where string, args ...any) error {
	_, err := db.ExecContext(ctx,
		`UPDATE host_tags SET first_seen = coalesce((
		   SELECT received_at FROM messages
		    WHERE hostname = host_tags.hostname AND received_at >= ?
		      AND coalesce(tag, '') = host_tags.tag
		    ORDER BY received_at LIMIT 1), first_seen)
		 WHERE `+where, append([]any{since}, args...)...)
	return err
}

const retentionDeleteQuery = `DELETE FROM messages WHERE id IN (
	SELECT id FROM messages WHERE received_at < ? ORDER BY received_at LIMIT %d
)`

// cleanup deletes messages older than SYSLOG_DB_RETENTION_DAYS and
// message_stats_history buckets older than SYSLOG_STATS_RETENTION_DAYS. Each
// part runs only if its retention is enabled (> 0).
func (w *Writer) cleanup(now time.Time) error {
	w.mu.Lock()
	db := w.db
	w.mu.Unlock()
	if db == nil || (w.retentionDays <= 0 && w.statsRetentionDays <= 0) {
		return nil
	}

	start := time.Now()
	deleted, statsDeleted := 0, 0
	var attrs []any

	if w.retentionDays > 0 {
		olderThan := now.Add(-time.Duration(w.retentionDays) * dayMs)
		n, err := w.deleteInBatches(db, retentionDeleteQuery, olderThan.UnixMilli())
		deleted = n
		metrics.DBRowsDeleted.Add(float64(deleted))
		if err != nil {
			if deleted > 0 {
				if refreshErr := refreshHostTagsFirstSeen(context.WithoutCancel(w.ctx), db, math.MinInt64,
					"first_seen < ?", olderThan.UnixMilli()); refreshErr != nil {
					w.logger.Error("Failed to update first seen of host tags after failed retention",
						"err", refreshErr,
						"deleted", deleted)
				}
			}
			w.recordError(&w.lastRetentionError, err)
			w.logger.Error("Failed to delete old messages",
				"err", err,
				"deleted", deleted,
				"durationMs", durationMs(time.Since(start)))
			return err
		}
		attrs = append(attrs, "olderThan", olderThan)

		// Messages older than the cutoff are gone: rows whose first_seen lies
		// before it move to their oldest remaining message.
		if deleted > 0 {
			cutoff := olderThan.UnixMilli()
			if err := refreshHostTagsFirstSeen(w.ctx, db, cutoff, "first_seen < ?", cutoff); err != nil {
				w.recordError(&w.lastRetentionError, err)
				w.logger.Error("Failed to update first seen of host tags",
					"err", err,
					"deleted", deleted,
					"durationMs", durationMs(time.Since(start)))
				return err
			}
		}
	}

	if w.statsRetentionDays > 0 {
		// Only whole hours before the cutoff: the bucket that contains the
		// cutoff is kept
		olderThanMs := now.Add(-time.Duration(w.statsRetentionDays) * dayMs).UnixMilli()
		cutoff := olderThanMs - olderThanMs%3600000
		n, err := w.deleteInBatches(db,
			`DELETE FROM message_stats_history WHERE (bucket, hostname, severity) IN (
				SELECT bucket, hostname, severity FROM message_stats_history WHERE bucket < ? LIMIT %d
			)`, cutoff)
		statsDeleted = n
		if err != nil {
			w.recordError(&w.lastRetentionError, err)
			w.logger.Error("Failed to delete old message statistics",
				"err", err,
				"deleted", deleted,
				"statsDeleted", statsDeleted,
				"durationMs", durationMs(time.Since(start)))
			return err
		}
		attrs = append(attrs, "statsDeleted", statsDeleted, "statsOlderThan", time.UnixMilli(cutoff))
	}

	if deleted > 0 || statsDeleted > 0 {
		if _, err := db.Exec("PRAGMA incremental_vacuum"); err != nil {
			w.logger.Warn("Incremental vacuum failed", "err", err)
		}
	}

	// Every run is logged, also without deletions, so the log shows that the
	// retention ran and how long it took (including the vacuum)
	msg := "No expired messages"
	if deleted > 0 {
		msg = "Deleted expired messages"
	}
	attrs = append([]any{"deleted", deleted}, attrs...)
	attrs = append(attrs, "durationMs", durationMs(time.Since(start)))
	w.logger.Info(msg, attrs...)

	return nil
}

// deleteInBatches runs query (with %d for the batch size and one ? for arg)
// until a batch deletes fewer than RetentionBatchSize rows, so the receiver
// can write in between. Returns the number of deleted rows.
func (w *Writer) deleteInBatches(db *sql.DB, query string, arg any) (int, error) {
	query = fmt.Sprintf(query, RetentionBatchSize)
	deleted := 0
	for {
		result, err := db.ExecContext(w.ctx, query, arg)
		if err != nil {
			return deleted, err
		}
		changes, _ := result.RowsAffected()
		deleted += int(changes)
		if changes < int64(RetentionBatchSize) {
			return deleted, nil
		}
	}
}

// durationMs returns d in milliseconds with microsecond precision, for log
// attributes (e.g. 0.412 instead of 0).
func durationMs(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}

// flushLoop periodically flushes pending messages
func (w *Writer) flushLoop() {
	defer w.wg.Done()
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-w.flushTicker.C:
			w.Flush()
		}
	}
}

// retentionLoop runs the retention at startup and daily at 00:45 local time
func (w *Writer) retentionLoop() {
	defer w.wg.Done()
	w.runRetention()
	for {
		timer := time.NewTimer(time.Until(schedule.NextDaily(time.Now(), retentionHour, retentionMinute)))
		select {
		case <-w.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			w.runRetention()
		}
	}
}

// runRetention runs one cleanup without overlapping runs. A successful run
// clears the last retention error.
func (w *Writer) runRetention() {
	w.mu.Lock()
	if w.isCleaning {
		w.mu.Unlock()
		return
	}
	w.isCleaning = true
	w.mu.Unlock()

	err := w.cleanup(time.Now())

	w.mu.Lock()
	now := time.Now()
	w.lastRetentionRunAt = &now
	if err == nil {
		w.lastRetentionError = nil
	}
	w.isCleaning = false
	w.mu.Unlock()
}

// HealthStatus is the state of the database writer for the health check.
type HealthStatus struct {
	Path               string
	IsOpen             bool
	PendingRows        int
	SizeBytes          int64 // database file plus WAL file
	LastWriteError     *ErrorRecord
	LastRetentionError *ErrorRecord
}

// PendingRows returns the number of messages waiting for the next batch.
func (w *Writer) PendingRows() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.pending)
}

// SizeBytes returns the size of the database file plus its WAL file.
func (w *Writer) SizeBytes() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.sizeBytes()
}

// HealthStatus returns the state of the database writer.
func (w *Writer) HealthStatus() HealthStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	return HealthStatus{
		Path:               w.dbPath,
		IsOpen:             w.db != nil,
		PendingRows:        len(w.pending),
		SizeBytes:          w.sizeBytes(),
		LastWriteError:     w.lastWriteError,
		LastRetentionError: w.lastRetentionError,
	}
}

// sizeBytes returns the size of the database file plus its WAL file.
func (w *Writer) sizeBytes() int64 {
	var size int64
	for _, suffix := range []string{"", "-wal"} {
		if info, err := os.Stat(w.dbPath + suffix); err == nil {
			size += info.Size()
		}
	}
	return size
}

// restoreRows puts failed rows back in the buffer
func (w *Writer) restoreRows(rows []MessageRow) {
	w.mu.Lock()
	defer w.mu.Unlock()

	merged := make([]MessageRow, 0, len(rows)+len(w.pending))
	merged = append(merged, rows...)
	merged = append(merged, w.pending...)
	w.pending = merged

	if len(w.pending) > MaxPendingRows {
		dropped := len(w.pending) - MaxPendingRows
		w.pending = append([]MessageRow(nil), w.pending[dropped:]...)
		metrics.DBRowsDropped.Add(float64(dropped))
		w.logger.Error(fmt.Sprintf("Database buffer full, dropped %d oldest messages", dropped))
	}
}

// DeleteHostMessages deletes all messages for a host in batches and returns
// the number of deleted messages and message_stats_history rows. If
// deleteHostEntry is true (Remove host), it also deletes the host's
// message_stats_history rows and its hosts entry; otherwise the history is
// kept, as it records what was received.
func (w *Writer) DeleteHostMessages(ctx context.Context, hostname string, deleteHostEntry bool) (int, int, error) {
	deleted, historyDeleted, _, err := w.DeleteHostMessagesProgress(ctx, hostname, deleteHostEntry, nil)
	return deleted, historyDeleted, err
}

// DeleteHostMessagesProgress reports committed batch totals. The callback must
// return promptly; cancellation never discards counts from completed batches.
// hostEntryKept is true if Remove host kept the hosts entry because the host
// sent new messages while its history was being deleted.
func (w *Writer) DeleteHostMessagesProgress(ctx context.Context, hostname string, deleteHostEntry bool, progress func(int, int)) (deleted, historyDeleted int, hostEntryKept bool, err error) {
	w.mu.Lock()
	db := w.db
	w.mu.Unlock()
	if db == nil {
		return 0, 0, false, fmt.Errorf("database not available")
	}

	defer func() {
		metrics.DBRowsDeleted.Add(float64(deleted))
	}()
	// A cancelled deletion (service shutdown) leaves the newest messages of
	// the host; host_tags rows whose oldest messages are gone move their
	// first_seen to the oldest remaining one. After a complete deletion no
	// row of the host is left (the trigger removed them, rows of messages
	// arriving afterwards start anew). Also runs when ctx is cancelled.
	defer func() {
		if deleted == 0 {
			return
		}
		if err := refreshHostTagsFirstSeen(context.WithoutCancel(ctx), db, math.MinInt64,
			"hostname = ?", hostname); err != nil {
			w.logger.Warn("Failed to update first seen of host tags", "hostname", hostname, "err", err)
		}
	}()
	report := func() {
		if progress != nil {
			progress(deleted, historyDeleted)
		}
	}

	for {
		result, err := db.ExecContext(ctx,
			fmt.Sprintf(`DELETE FROM messages WHERE id IN (
				SELECT id FROM messages WHERE hostname = ? ORDER BY id LIMIT %d
			)`, RetentionBatchSize),
			hostname)

		if err != nil {
			w.logger.Error("Failed to delete messages for host",
				"hostname", hostname,
				"err", err,
				"deleted", deleted)
			return deleted, historyDeleted, false, err
		}

		changes, _ := result.RowsAffected()
		deleted += int(changes)
		report()

		if changes < int64(RetentionBatchSize) {
			break
		}
	}

	if deleteHostEntry {
		n, kept, err := w.deleteHostHistoryAndEntry(ctx, db, hostname, func(n int) {
			historyDeleted = n
			report()
		})
		historyDeleted = n
		hostEntryKept = kept
		if err != nil {
			w.logger.Error("Failed to delete host entry and history",
				"hostname", hostname,
				"err", err,
				"deleted", deleted,
				"deletedHistoryRows", historyDeleted)
			return deleted, historyDeleted, false, err
		}
	}

	if deleted > 0 || historyDeleted > 0 {
		if _, err := db.ExecContext(ctx, "PRAGMA incremental_vacuum"); err != nil {
			w.logger.Warn("Incremental vacuum failed after delete", "err", err)
		}
	}

	return deleted, historyDeleted, hostEntryKept, nil
}

// deleteHostHistoryAndEntry deletes the message_stats_history rows of a host
// and its hosts entry. The history is deleted in batches of about
// RetentionBatchSize rows along the primary key (bucket first), so each batch
// continues after the previous one instead of scanning the table again. The
// rows of messages arriving meanwhile are deleted in the last step, in one
// transaction with the hosts entry. The entry is kept if new messages arrived
// after the message deletion, so they remain represented in the hosts table;
// its first_seen then moves to the oldest of these messages (sender, last_seen
// and last_severity already come from them), so the host appears as new. Their
// history rows are deleted with the rest, so the daily chart misses them.
// Returns the number of deleted history rows and whether the entry was kept.
func (w *Writer) deleteHostHistoryAndEntry(ctx context.Context, db *sql.DB, hostname string, progress func(int)) (int, bool, error) {
	deleted := 0
	var from int64 = math.MinInt64
	for {
		var last sql.NullInt64
		err := db.QueryRowContext(ctx,
			fmt.Sprintf(`SELECT max(bucket) FROM (
				SELECT bucket FROM message_stats_history
				 WHERE bucket >= ? AND hostname = ? ORDER BY bucket LIMIT %d
			)`, RetentionBatchSize),
			from, hostname).Scan(&last)
		if err != nil {
			return deleted, false, err
		}
		if !last.Valid {
			break
		}
		result, err := db.ExecContext(ctx,
			`DELETE FROM message_stats_history WHERE hostname = ? AND bucket BETWEEN ? AND ?`,
			hostname, from, last.Int64)
		if err != nil {
			return deleted, false, err
		}
		changes, _ := result.RowsAffected()
		deleted += int(changes)
		progress(deleted)
		if last.Int64 == math.MaxInt64 {
			break
		}
		from = last.Int64 + 1
	}

	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return deleted, false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx,
		`DELETE FROM message_stats_history WHERE hostname = ? AND bucket >= ?`, hostname, from)
	if err != nil {
		return deleted, false, err
	}
	changes, _ := result.RowsAffected()
	result, err = tx.ExecContext(ctx, `DELETE FROM hosts WHERE hostname = ?
		AND NOT EXISTS (SELECT 1 FROM messages WHERE hostname = ?)`, hostname, hostname)
	if err != nil {
		return deleted, false, err
	}
	removed, _ := result.RowsAffected()
	kept := false
	if removed == 0 {
		result, err = tx.ExecContext(ctx, `UPDATE hosts SET first_seen =
			(SELECT min(received_at) FROM messages WHERE hostname = ?) WHERE hostname = ?`, hostname, hostname)
		if err != nil {
			return deleted, false, err
		}
		n, _ := result.RowsAffected()
		kept = n > 0
	}
	if err := tx.Commit(); err != nil {
		return deleted, false, err
	}
	return deleted + int(changes), kept, nil
}

// recordError records an error with timestamp
func (w *Writer) recordError(errRecord **ErrorRecord, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	*errRecord = &ErrorRecord{
		At:      time.Now(),
		Message: err.Error(),
	}
}
