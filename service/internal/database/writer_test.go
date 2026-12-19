// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package database

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/message"
)

func newTestWriter(t *testing.T, retentionDays int) (*Writer, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "syslog.db")
	cfg := &config.Config{
		SyslogDBEnabled:       true,
		SyslogDBPath:          path,
		SyslogDBFlushInterval: 3600000, // flush only when the test says so
		SyslogDBRetentionDays: retentionDays,
	}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	w := New(cfg, log)
	if err := w.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	return w, path
}

func openReadOnly(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestWriterCreatesSchemaAndStoresMessages(t *testing.T) {
	w, path := newTestWriter(t, 0)

	now := time.Now()
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app[42]: first", now, ""))
	w.Add(message.Parse("<131>Dec  1 12:00:01 host-a app[42]: second", now.Add(time.Second), ""))
	w.Add(message.Parse("<14>Dec  1 12:00:02 host-b other: third", now.Add(2*time.Second), ""))

	n, err := w.Flush()
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if n != 3 {
		t.Fatalf("Flush wrote %d rows, want 3", n)
	}
	if err := w.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}

	db := openReadOnly(t, path)

	var appID, version int
	if err := db.QueryRow("PRAGMA application_id").Scan(&appID); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if appID != ApplicationID || version != SchemaVersion {
		t.Fatalf("application_id=%#x user_version=%d, want %#x/%d", appID, version, ApplicationID, SchemaVersion)
	}

	var messages int
	if err := db.QueryRow("SELECT count(*) FROM messages").Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if messages != 3 {
		t.Fatalf("messages=%d, want 3", messages)
	}

	var count, lastSeverity int
	if err := db.QueryRow("SELECT message_count, last_severity FROM hosts WHERE hostname = 'host-a'").
		Scan(&count, &lastSeverity); err != nil {
		t.Fatal(err)
	}
	if count != 2 || lastSeverity != 3 {
		t.Fatalf("host-a count=%d last_severity=%d, want 2/3", count, lastSeverity)
	}

	// Full-text index is filled by the trigger
	var hits int
	if err := db.QueryRow("SELECT count(*) FROM messages_fts WHERE messages_fts MATCH 'second'").Scan(&hits); err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("FTS hits=%d, want 1", hits)
	}
}

func TestWriterReopensExistingDatabase(t *testing.T) {
	w, path := newTestWriter(t, 0)
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: one", time.Now(), ""))
	if err := w.Stop(); err != nil { // Stop flushes the pending row
		t.Fatal(err)
	}

	cfg := *w.config
	w2 := New(&cfg, w.logger)
	if err := w2.Start(); err != nil {
		t.Fatalf("second Start: %v", err)
	}
	w2.Add(message.Parse("<134>Dec  1 12:00:01 host-a app: two", time.Now(), ""))
	if err := w2.Stop(); err != nil {
		t.Fatal(err)
	}

	var messages, count int
	db := openReadOnly(t, path)
	if err := db.QueryRow("SELECT count(*) FROM messages").Scan(&messages); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT message_count FROM hosts WHERE hostname = 'host-a'").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if messages != 2 || count != 2 {
		t.Fatalf("messages=%d host count=%d, want 2/2", messages, count)
	}
}

func TestWriterRetentionDeletesOldMessages(t *testing.T) {
	w, path := newTestWriter(t, 14)

	now := time.Now()
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: old", now.Add(-20*24*time.Hour), ""))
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

	var remaining string
	if err := openReadOnly(t, path).QueryRow("SELECT group_concat(message) FROM messages").Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != "new" {
		t.Fatalf("remaining messages %q, want %q", remaining, "new")
	}

	// the delete trigger removes the hour whose count dropped to 0
	hour := now.UnixMilli() - now.UnixMilli()%3600000
	want := map[statsKey]int64{{hour, "host-a", 6}: 1}
	if got := hourlyStats(t, openReadOnly(t, path)); !equalStats(got, want) {
		t.Fatalf("hourly stats %v, want %v", got, want)
	}
}

func TestRetentionDeletionQueryPlan(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()

	rows, err := w.db.Query("EXPLAIN QUERY PLAN "+fmt.Sprintf(retentionDeleteQuery, RetentionBatchSize), int64(0))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	detail := strings.Join(plan, "\n")
	want := "SEARCH messages USING COVERING INDEX messages_received_at_severity_hostname (received_at<?)"
	if !strings.Contains(detail, want) || strings.Contains(detail, "SCAN messages") || strings.Contains(detail, "USE TEMP B-TREE") {
		t.Errorf("unexpected query plan:\n%s\nwant %s", detail, want)
	}
}

type statsKey struct {
	bucket   int64
	hostname string
	severity int64
}

func hourlyStats(t *testing.T, db *sql.DB) map[statsKey]int64 {
	t.Helper()
	return tableStats(t, db, "message_stats_hourly")
}

func historyStats(t *testing.T, db *sql.DB) map[statsKey]int64 {
	t.Helper()
	return tableStats(t, db, "message_stats_history")
}

func tableStats(t *testing.T, db *sql.DB, table string) map[statsKey]int64 {
	t.Helper()
	rows, err := db.Query("SELECT bucket, hostname, severity, count FROM " + table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	stats := map[statsKey]int64{}
	for rows.Next() {
		var k statsKey
		var count int64
		if err := rows.Scan(&k.bucket, &k.hostname, &k.severity, &count); err != nil {
			t.Fatal(err)
		}
		stats[k] = count
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return stats
}

func equalStats(a, b map[statsKey]int64) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestWriterMigratesVersion2ToHourlyStats(t *testing.T) {
	path := filepath.Join(t.TempDir(), "syslog.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	w := &Writer{}
	for v := 1; v <= 2; v++ {
		if _, err := db.Exec(w.getMigration(v)); err != nil {
			t.Fatal(err)
		}
	}
	// 10:00:00 and 10:59:59 share a bucket, 11:00:00 starts the next one
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC).UnixMilli()
	for _, m := range []struct {
		at       int64
		hostname string
		severity any
	}{
		{base, "host-a", 6},
		{base + 3599999, "host-a", 6},
		{base + 3600000, "host-a", 3},
		{base, "host-b", nil},
	} {
		if _, err := db.Exec(`INSERT INTO messages (received_at, timestamp, hostname, severity, message, format)
			VALUES (?, ?, ?, ?, 'x', 'fallback')`, m.at, m.at, m.hostname, m.severity); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("PRAGMA user_version = 2; PRAGMA application_id = 1346915416"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	cfg := &config.Config{
		SyslogDBEnabled:       true,
		SyslogDBPath:          path,
		SyslogDBFlushInterval: 3600000,
	}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	writer := New(cfg, log)
	if err := writer.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// the insert trigger counts new messages
	writer.Add(message.Parse("<134>Dec  1 10:30:00 host-a app: live", time.UnixMilli(base+1800000), ""))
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
		{base, "host-a", 6}:           3,
		{base + 3600000, "host-a", 3}: 1,
		{base, "host-b", -1}:          1,
	}
	if got := hourlyStats(t, ro); !equalStats(got, want) {
		t.Fatalf("hourly stats %v, want %v", got, want)
	}
}

func TestWriterAddIsNoOpWhenNotStarted(t *testing.T) {
	cfg := &config.Config{SyslogDBPath: filepath.Join(t.TempDir(), "x.db")}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	w := New(cfg, log)
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: x", time.Now(), ""))
	if n, err := w.Flush(); n != 0 || err != nil {
		t.Fatalf("Flush on unstarted writer = %d, %v", n, err)
	}
}

func TestWriterMigratesVersion1ToCoveringIndexes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "syslog.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	w := &Writer{}
	if _, err := db.Exec(w.getMigration(1)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 1; PRAGMA application_id = 1346915416"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	cfg := &config.Config{
		SyslogDBEnabled:       true,
		SyslogDBPath:          path,
		SyslogDBFlushInterval: 3600000,
	}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	writer := New(cfg, log)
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
	indexes := map[string]bool{}
	rows, err := ro.Query("SELECT name FROM sqlite_schema WHERE type = 'index' AND tbl_name = 'messages'")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		indexes[name] = true
	}
	for name, want := range map[string]bool{
		"messages_received_at_severity_hostname": true,
		"messages_hostname_received_at_severity": true,
		"messages_severity_received_at":          true,
		"messages_received_at":                   false,
		"messages_hostname_received_at":          false,
	} {
		if indexes[name] != want {
			t.Errorf("index %s present=%v, want %v", name, indexes[name], want)
		}
	}
}

func TestWriterRetentionLogsEveryRunWithDuration(t *testing.T) {
	// Started without retention, so no run at startup runs concurrently with
	// the runs below; the logger is set before Start (no data race)
	var buf bytes.Buffer
	cfg := &config.Config{
		SyslogDBEnabled:       true,
		SyslogDBPath:          filepath.Join(t.TempDir(), "syslog.db"),
		SyslogDBFlushInterval: 3600000,
	}
	w := New(cfg, &logging.Logger{Logger: slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))})
	if err := w.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	w.retentionDays = 14

	now := time.Now()
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: new", now, ""))
	if _, err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := w.cleanup(now); err != nil { // nothing expired
		t.Fatalf("cleanup: %v", err)
	}
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: old", now.Add(-20*24*time.Hour), ""))
	if _, err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := w.cleanup(now); err != nil { // one expired
		t.Fatalf("cleanup: %v", err)
	}
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}

	type run struct {
		msg     string
		deleted float64
	}
	var runs []run
	for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		var rec map[string]any
		if err := json.Unmarshal(line, &rec); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		if rec["msg"] != "No expired messages" && rec["msg"] != "Deleted expired messages" {
			continue
		}
		if rec["level"] != "INFO" {
			t.Fatalf("level=%v, want INFO", rec["level"])
		}
		if d, ok := rec["durationMs"].(float64); !ok || d < 0 {
			t.Fatalf("durationMs=%v, want a number >= 0", rec["durationMs"])
		}
		if _, ok := rec["olderThan"].(string); !ok {
			t.Fatalf("olderThan=%v, want a time", rec["olderThan"])
		}
		runs = append(runs, run{rec["msg"].(string), rec["deleted"].(float64)})
	}
	want := []run{{"No expired messages", 0}, {"Deleted expired messages", 1}}
	if len(runs) != len(want) || runs[0] != want[0] || runs[1] != want[1] {
		t.Fatalf("retention log lines %v, want %v", runs, want)
	}
}
