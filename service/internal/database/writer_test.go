// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package database

import (
	"database/sql"
	"io"
	"log/slog"
	"path/filepath"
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
