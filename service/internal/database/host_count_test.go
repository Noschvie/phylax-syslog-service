// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package database

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/message"
)

func assertHostCounts(t *testing.T, db *sql.DB, want map[string]int) {
	t.Helper()
	for host, count := range want {
		got := countRows(t, db, "SELECT message_count FROM hosts WHERE hostname = ?", host)
		stored := countRows(t, db, "SELECT count(*) FROM messages WHERE hostname = ?", host)
		if got != count || stored != count {
			t.Errorf("%s: host count=%d, stored=%d, want %d", host, got, stored, count)
		}
	}
}

func TestMigrationRecountsStoredHostMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "syslog.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	old := &Writer{}
	for v := 1; v <= 4; v++ {
		if _, err := db.Exec(old.getMigration(v)); err != nil {
			t.Fatal(err)
		}
	}
	for _, host := range []string{"host-a", "host-a", "host-b", "orphan"} {
		insertMessage(t, db, 1, host, 6)
	}
	if _, err := db.Exec(`INSERT INTO hosts (hostname, first_seen, last_seen, message_count)
		VALUES ('host-a', 1, 2, 99), ('host-b', 1, 2, 0), ('host-c', 1, 2, 42);
		PRAGMA application_id = 1346915416; PRAGMA user_version = 4`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	cfg := &config.Config{SyslogDBPath: path, SyslogDBFlushInterval: 3600000}
	w := New(cfg, &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	assertHostCounts(t, w.db, map[string]int{"host-a": 2, "host-b": 1, "host-c": 0, "orphan": 1})

	w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: new", time.Now(), ""))
	if _, err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	assertHostCounts(t, w.db, map[string]int{"host-a": 3, "host-b": 1, "host-c": 0, "orphan": 1})
}

func TestRetentionMaintainsStoredHostCounts(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	w.retentionDays = 14
	now := time.Now()
	for _, row := range []struct {
		host string
		at   time.Time
	}{
		{"host-a", now.Add(-15 * dayMs)},
		{"host-a", now.Add(-14 * dayMs)},
		{"host-b", now.Add(-15 * dayMs)},
		{"host-c", now},
	} {
		w.Add(message.Parse("<134>Dec  1 12:00:00 "+row.host+" app: test", row.at, ""))
	}
	if _, err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if err := w.cleanup(now); err != nil {
		t.Fatal(err)
	}
	assertHostCounts(t, w.db, map[string]int{"host-a": 1, "host-b": 0, "host-c": 1})
	if err := w.cleanup(now); err != nil {
		t.Fatal(err)
	}
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-b app: new", now, ""))
	if _, err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	assertHostCounts(t, w.db, map[string]int{"host-a": 1, "host-b": 1, "host-c": 1})
}

func TestRetentionFailedBatchRollsBackHostCounts(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	w.retentionDays = 14
	now := time.Now()
	for i := 0; i < RetentionBatchSize+2; i++ {
		w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: old", now.Add(-15*dayMs), ""))
	}
	if _, err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Exec(`CREATE TRIGGER test_fail_delete BEFORE DELETE ON messages
		WHEN old.id = 5002 BEGIN SELECT RAISE(ABORT, 'test failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := w.cleanup(now); err == nil {
		t.Fatal("expected retention failure")
	}
	assertHostCounts(t, w.db, map[string]int{"host-a": 2})
	if _, err := w.db.Exec("DROP TRIGGER test_fail_delete"); err != nil {
		t.Fatal(err)
	}
	if err := w.cleanup(now); err != nil {
		t.Fatal(err)
	}
	assertHostCounts(t, w.db, map[string]int{"host-a": 0})
}

func TestCancelledHostDeletionCountsCommittedBatches(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	for i := 0; i < RetentionBatchSize+1; i++ {
		w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: test", time.Now(), ""))
	}
	if _, err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deleted, _, _, err := w.DeleteHostMessagesProgress(ctx, "host-a", false, func(deleted, _ int) {
		if deleted == RetentionBatchSize {
			assertHostCounts(t, w.db, map[string]int{"host-a": 1})
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || deleted != RetentionBatchSize {
		t.Fatalf("deleted=%d err=%v", deleted, err)
	}
	assertHostCounts(t, w.db, map[string]int{"host-a": 1})
}

func TestRemoveHostKeepsEntryForMessagesArrivingDuringHistoryDeletion(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	now := time.Now()
	seedDeleteHostData(t, w, now)
	added := false
	later := now.Add(time.Minute)
	_, _, kept, err := w.DeleteHostMessagesProgress(context.Background(), "host-a", true, func(_, history int) {
		if history > 0 && !added {
			added = true
			w.Add(message.Parse("<134>Dec  1 12:01:00 host-a app: new", later, ""))
			if _, err := w.Flush(); err != nil {
				t.Fatal(err)
			}
		}
	})
	if err != nil || !added || !kept {
		t.Fatalf("added=%v kept=%v err=%v", added, kept, err)
	}
	assertHostCounts(t, w.db, map[string]int{"host-a": 1, "host-b": 1})
	// The kept entry starts anew with the messages that arrived meanwhile.
	var firstSeen, lastSeen int64
	if err := w.db.QueryRow(`SELECT first_seen, last_seen FROM hosts WHERE hostname = 'host-a'`).Scan(&firstSeen, &lastSeen); err != nil {
		t.Fatal(err)
	}
	if firstSeen != later.UnixMilli() || lastSeen != later.UnixMilli() {
		t.Fatalf("first_seen=%d last_seen=%d, want both %d", firstSeen, lastSeen, later.UnixMilli())
	}
}

func TestRemoveHostWithoutNewMessagesReportsEntryRemoved(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	seedDeleteHostData(t, w, time.Now())
	_, _, kept, err := w.DeleteHostMessagesProgress(context.Background(), "host-a", true, nil)
	if err != nil || kept {
		t.Fatalf("kept=%v err=%v", kept, err)
	}
	assertHostCounts(t, w.db, map[string]int{"host-b": 1})
	if n := countRows(t, w.db, "SELECT count(*) FROM hosts WHERE hostname = 'host-a'"); n != 0 {
		t.Fatal("hosts entry of host-a still there")
	}
}
