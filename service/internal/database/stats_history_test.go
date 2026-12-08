// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package database

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/message"
)

// newWriterWithoutRetention starts a writer with both retentions off, so no
// run at startup races with the cleanup calls of a test; tests set
// retentionDays and statsRetentionDays afterwards.
func newWriterWithoutRetention(t *testing.T, logger *logging.Logger) (*Writer, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "syslog.db")
	cfg := &config.Config{
		SyslogDBEnabled:       true,
		SyslogDBPath:          path,
		SyslogDBFlushInterval: 3600000,
	}
	if logger == nil {
		logger = &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	}
	w := New(cfg, logger)
	if err := w.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return w, path
}

func insertMessage(t *testing.T, db *sql.DB, receivedAt int64, hostname string, severity any) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO messages (received_at, timestamp, hostname, severity, message, format)
		VALUES (?, ?, ?, ?, 'x', 'fallback')`, receivedAt, receivedAt, hostname, severity); err != nil {
		t.Fatal(err)
	}
}

func TestStatsHistoryInsertTriggerCountsUTCHours(t *testing.T) {
	w, path := newWriterWithoutRetention(t, nil)

	// 10:00:00 and 10:59:59.999 share a bucket, 11:00:00 starts the next one
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).UnixMilli()
	insertMessage(t, w.db, base, "host-a", 6)
	insertMessage(t, w.db, base+3599999, "host-a", 6)
	insertMessage(t, w.db, base+3600000, "host-a", 6)
	insertMessage(t, w.db, base+60000, "host-a", 3)
	insertMessage(t, w.db, base+60000, "host-b", nil)
	// and through the writer
	w.Add(message.Parse("<131>Dec  1 10:30:00 host-b app: via writer", time.UnixMilli(base+1800000), ""))
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}

	want := map[statsKey]int64{
		{base, "host-a", 6}:           2,
		{base + 3600000, "host-a", 6}: 1,
		{base, "host-a", 3}:           1,
		{base, "host-b", -1}:          1,
		{base, "host-b", 3}:           1,
	}
	if got := historyStats(t, openReadOnly(t, path)); !equalStats(got, want) {
		t.Fatalf("history %v, want %v", got, want)
	}
}

func TestMessageRetentionLeavesStatsHistoryUntouched(t *testing.T) {
	w, path := newWriterWithoutRetention(t, nil)
	w.retentionDays = 14

	now := time.Now()
	old := now.Add(-20 * 24 * time.Hour)
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: old", old, ""))
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: new", now, ""))
	if _, err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := w.cleanup(now); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}

	db := openReadOnly(t, path)
	var messages int
	if err := db.QueryRow("SELECT count(*) FROM messages").Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if messages != 1 {
		t.Fatalf("messages=%d, want 1", messages)
	}
	hour := func(at time.Time) int64 { return at.UnixMilli() - at.UnixMilli()%3600000 }
	if got, want := hourlyStats(t, db), map[statsKey]int64{{hour(now), "host-a", 6}: 1}; !equalStats(got, want) {
		t.Fatalf("hourly stats %v, want %v", got, want)
	}
	want := map[statsKey]int64{{hour(old), "host-a", 6}: 1, {hour(now), "host-a", 6}: 1}
	if got := historyStats(t, db); !equalStats(got, want) {
		t.Fatalf("history %v, want %v", got, want)
	}
}

func TestStatsRetentionDeletesOnlyOldBuckets(t *testing.T) {
	var buf bytes.Buffer
	w, path := newWriterWithoutRetention(t,
		&logging.Logger{Logger: slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))})
	w.statsRetentionDays = 31

	now := time.Date(2026, 12, 5, 21, 30, 0, 0, time.UTC)
	cutoff := now.Add(-31 * 24 * time.Hour) // 2026-11-04 21:30, its bucket starts 21:00
	for _, at := range []time.Time{
		now.Add(-40 * 24 * time.Hour), // deleted
		cutoff.Add(-31 * time.Minute), // 20:59, deleted
		cutoff.Add(-30 * time.Minute), // 21:00, kept: the bucket contains the cutoff
		now,                           // kept
	} {
		insertMessage(t, w.db, at.UnixMilli(), "host-a", 6)
	}
	if err := w.cleanup(now); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}

	db := openReadOnly(t, path)
	hour := func(at time.Time) int64 { return at.UnixMilli() - at.UnixMilli()%3600000 }
	want := map[statsKey]int64{{hour(cutoff), "host-a", 6}: 1, {hour(now), "host-a", 6}: 1}
	if got := historyStats(t, db); !equalStats(got, want) {
		t.Fatalf("history %v, want %v", got, want)
	}
	// the message retention is off: messages and hourly stats stay
	var messages int
	if err := db.QueryRow("SELECT count(*) FROM messages").Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if messages != 4 || len(hourlyStats(t, db)) != 4 {
		t.Fatalf("messages=%d hourly rows=%d, want 4/4", messages, len(hourlyStats(t, db)))
	}

	// the run is reported in the retention log line
	var found bool
	for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		var rec map[string]any
		if err := json.Unmarshal(line, &rec); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		if rec["msg"] != "No expired messages" {
			continue
		}
		found = true
		if rec["statsDeleted"] != float64(2) || rec["deleted"] != float64(0) {
			t.Fatalf("statsDeleted=%v deleted=%v, want 2/0", rec["statsDeleted"], rec["deleted"])
		}
		if rec["statsOlderThan"] != time.UnixMilli(hour(cutoff)).Format(time.RFC3339Nano) {
			t.Fatalf("statsOlderThan=%v, want %v", rec["statsOlderThan"], time.UnixMilli(hour(cutoff)))
		}
		if _, ok := rec["olderThan"]; ok {
			t.Fatalf("olderThan=%v, want none with the message retention off", rec["olderThan"])
		}
	}
	if !found {
		t.Fatalf("no retention log line in %s", buf.String())
	}
}

func TestWriterMigratesVersion3ToStatsHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "syslog.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	w := &Writer{}
	for v := 1; v <= 3; v++ {
		if _, err := db.Exec(w.getMigration(v)); err != nil {
			t.Fatal(err)
		}
	}
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).UnixMilli()
	insertMessage(t, db, base, "host-a", 6)
	insertMessage(t, db, base+3599999, "host-a", 6)
	insertMessage(t, db, base+3600000, "host-a", 3)
	insertMessage(t, db, base, "host-b", nil)
	if _, err := db.Exec("PRAGMA user_version = 3; PRAGMA application_id = 1346915416"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	cfg := &config.Config{SyslogDBEnabled: true, SyslogDBPath: path, SyslogDBFlushInterval: 3600000}
	writer := New(cfg, &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := writer.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if err := writer.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	ro := openReadOnly(t, path)
	var version int
	if err := ro.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version != SchemaVersion {
		t.Fatalf("user_version=%d, want %d", version, SchemaVersion)
	}
	want := map[statsKey]int64{
		{base, "host-a", 6}:           2,
		{base + 3600000, "host-a", 3}: 1,
		{base, "host-b", -1}:          1,
	}
	if got := hourlyStats(t, ro); !equalStats(got, want) {
		t.Fatalf("hourly stats %v, want %v", got, want)
	}
	if got := historyStats(t, ro); !equalStats(got, want) {
		t.Fatalf("history %v, want %v (= message_stats_hourly)", got, want)
	}

	// only the insert trigger writes the history
	var triggers []string
	rows, err := ro.Query(`SELECT name FROM sqlite_schema
		WHERE type = 'trigger' AND sql LIKE '%message_stats_history%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		triggers = append(triggers, name)
	}
	rows.Close()
	if len(triggers) != 1 || triggers[0] != "messages_stats_history_insert" {
		t.Fatalf("triggers on message_stats_history %v, want [messages_stats_history_insert]", triggers)
	}

	// running the migration again changes nothing
	rw, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()
	if _, err := rw.Exec(w.getMigration(4)); err != nil {
		t.Fatalf("second migration: %v", err)
	}
	if got := historyStats(t, rw); !equalStats(got, want) {
		t.Fatalf("history after second migration %v, want %v", got, want)
	}
}
