// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package database

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"maps"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/message"
)

type hostTag struct {
	FirstSeen, LastSeen, Count int64
}

func readHostTags(t *testing.T, db *sql.DB, query string) map[hostTagKey]hostTag {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	result := map[hostTagKey]hostTag{}
	for rows.Next() {
		var key hostTagKey
		var value hostTag
		if err := rows.Scan(&key.Hostname, &key.Tag, &value.FirstSeen, &value.LastSeen, &value.Count); err != nil {
			t.Fatal(err)
		}
		result[key] = value
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}

// assertHostTags checks host_tags against want and against the stored
// messages (count, oldest and newest message per host and tag).
func assertHostTags(t *testing.T, db *sql.DB, want map[hostTagKey]hostTag) {
	t.Helper()
	got := readHostTags(t, db, `SELECT hostname, tag, first_seen, last_seen, message_count FROM host_tags`)
	stored := readHostTags(t, db, `SELECT hostname, coalesce(tag, ''), min(received_at), max(received_at), count(*)
		FROM messages GROUP BY 1, 2`)
	if !maps.Equal(got, stored) {
		t.Errorf("host_tags differ from the stored messages:\n got    %v\n stored %v", got, stored)
	}
	if want != nil && !maps.Equal(got, want) {
		t.Errorf("host_tags:\n got  %v\n want %v", got, want)
	}
}

func addMessages(t *testing.T, w *Writer, at time.Time, lines ...string) {
	t.Helper()
	for _, line := range lines {
		w.Add(message.Parse(line, at, ""))
	}
	if _, err := w.Flush(); err != nil {
		t.Fatal(err)
	}
}

func TestFlushAggregatesHostTags(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Minute)

	addMessages(t, w, t1,
		"<134>Dec  1 10:00:00 hadersdorf mosquitto[1234]: client connected",
		"<134>Dec  1 10:00:00 hadersdorf mosquitto: client disconnected",
		"<134>1 2026-12-01T10:00:00Z hadersdorf smart-irrigation 77 - - watering started",
		"<134>1 2026-12-01T10:00:00Z hadersdorf - - - - no app name",
		"<134>Dec  1 10:00:00 hadersdorf no tag here",
		"<134>Dec  1 10:00:00 poysbrunn knx2mqtt: forwarded")
	assertHostTags(t, w.db, map[hostTagKey]hostTag{
		{"hadersdorf", "mosquitto"}:        {t1.UnixMilli(), t1.UnixMilli(), 2},
		{"hadersdorf", "smart-irrigation"}: {t1.UnixMilli(), t1.UnixMilli(), 1},
		{"hadersdorf", ""}:                 {t1.UnixMilli(), t1.UnixMilli(), 2},
		{"poysbrunn", "knx2mqtt"}:          {t1.UnixMilli(), t1.UnixMilli(), 1},
	})

	addMessages(t, w, t2, "<134>Dec  1 10:01:00 hadersdorf mosquitto[1234]: again")
	assertHostTags(t, w.db, map[hostTagKey]hostTag{
		{"hadersdorf", "mosquitto"}:        {t1.UnixMilli(), t2.UnixMilli(), 3},
		{"hadersdorf", "smart-irrigation"}: {t1.UnixMilli(), t1.UnixMilli(), 1},
		{"hadersdorf", ""}:                 {t1.UnixMilli(), t1.UnixMilli(), 2},
		{"poysbrunn", "knx2mqtt"}:          {t1.UnixMilli(), t1.UnixMilli(), 1},
	})
}

func TestRetentionMaintainsHostTags(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	w.retentionDays = 14
	now := time.Now()
	old, kept, recent := now.Add(-15*dayMs), now.Add(-13*dayMs), now.Add(-time.Hour)

	addMessages(t, w, old,
		"<134>Dec  1 12:00:00 hadersdorf mosquitto: old",
		"<134>Dec  1 12:00:00 hadersdorf smart-irrigation: silent since",
		"<134>Dec  1 12:00:00 poysbrunn knx2mqtt: old")
	addMessages(t, w, kept, "<134>Dec  1 12:00:00 hadersdorf mosquitto: kept")
	addMessages(t, w, recent,
		"<134>Dec  1 12:00:00 hadersdorf mosquitto: recent",
		"<134>Dec  1 12:00:00 poysbrunn knx2mqtt: recent")

	if err := w.cleanup(now); err != nil {
		t.Fatal(err)
	}
	// smart-irrigation has no stored message left; first_seen moves to the
	// oldest remaining message.
	assertHostTags(t, w.db, map[hostTagKey]hostTag{
		{"hadersdorf", "mosquitto"}: {kept.UnixMilli(), recent.UnixMilli(), 2},
		{"poysbrunn", "knx2mqtt"}:   {recent.UnixMilli(), recent.UnixMilli(), 1},
	})
}

func TestRetentionFailedBatchKeepsHostTagsConsistent(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	w.retentionDays = 14
	now := time.Now()
	lines := make([]string, RetentionBatchSize+2)
	for i := range lines {
		lines[i] = "<134>Dec  1 12:00:00 host-a app: old"
	}
	addMessages(t, w, now.Add(-15*dayMs), lines...)
	addMessages(t, w, now, "<134>Dec  1 12:00:00 host-a app: new")
	if _, err := w.db.Exec(`CREATE TRIGGER test_fail_delete BEFORE DELETE ON messages
		WHEN old.id = 5002 BEGIN SELECT RAISE(ABORT, 'test failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := w.cleanup(now); err == nil {
		t.Fatal("expected retention failure")
	}
	assertHostTags(t, w.db, nil)
	if _, err := w.db.Exec("DROP TRIGGER test_fail_delete"); err != nil {
		t.Fatal(err)
	}
	if err := w.cleanup(now); err != nil {
		t.Fatal(err)
	}
	assertHostTags(t, w.db, map[hostTagKey]hostTag{
		{"host-a", "app"}: {now.UnixMilli(), now.UnixMilli(), 1},
	})
}

func TestRetentionFailedBatchRefreshesFirstSeen(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	w.retentionDays = 14
	now := time.Now()
	newerExpired, oldest := now.Add(-15*dayMs), now.Add(-16*dayMs)

	addMessages(t, w, newerExpired, "<134>Dec  1 12:00:00 host-a app: newer expired")
	lines := make([]string, RetentionBatchSize)
	for i := range lines {
		lines[i] = "<134>Dec  1 12:00:00 host-a app: oldest"
	}
	addMessages(t, w, oldest, lines...)
	addMessages(t, w, now, "<134>Dec  1 12:00:00 host-a app: new")
	if _, err := w.db.Exec(`CREATE TRIGGER test_fail_delete BEFORE DELETE ON messages
		WHEN old.id = 1 BEGIN SELECT RAISE(ABORT, 'test failure'); END`); err != nil {
		t.Fatal(err)
	}
	if err := w.cleanup(now); err == nil {
		t.Fatal("expected retention failure")
	}
	assertHostCounts(t, w.db, map[string]int{"host-a": 2})
	assertHostTags(t, w.db, map[hostTagKey]hostTag{
		{"host-a", "app"}: {newerExpired.UnixMilli(), now.UnixMilli(), 2},
	})
}

func TestDeleteMessagesRemovesHostTagsOfHost(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	now := time.Now()
	addMessages(t, w, now,
		"<134>Dec  1 12:00:00 host-a app: a1",
		"<134>Dec  1 12:00:00 host-a other: a2",
		"<134>Dec  1 12:00:00 host-b app: b1")
	for _, deleteHostEntry := range []bool{false, true} {
		if _, _, err := w.DeleteHostMessages(context.Background(), "host-a", deleteHostEntry); err != nil {
			t.Fatal(err)
		}
		assertHostTags(t, w.db, map[hostTagKey]hostTag{
			{"host-b", "app"}: {now.UnixMilli(), now.UnixMilli(), 1},
		})
	}
}

func TestRemoveHostKeepsHostTagsOfMessagesArrivingMeanwhile(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	now := time.Now()
	seedDeleteHostData(t, w, now)
	later := now.Add(time.Minute)
	added := false
	_, _, kept, err := w.DeleteHostMessagesProgress(context.Background(), "host-a", true, func(_, history int) {
		if history > 0 && !added {
			added = true
			addMessages(t, w, later, "<134>Dec  1 12:01:00 host-a app: new")
		}
	})
	if err != nil || !added || !kept {
		t.Fatalf("added=%v kept=%v err=%v", added, kept, err)
	}
	assertHostTags(t, w.db, map[hostTagKey]hostTag{
		{"host-a", "app"}: {later.UnixMilli(), later.UnixMilli(), 1},
		{"host-b", "app"}: {now.UnixMilli(), now.UnixMilli(), 1},
	})
}

// A cancelled deletion leaves the newest messages of the host; their row
// moves its first_seen to the oldest remaining message.
func TestCancelledDeletionUpdatesFirstSeenOfHostTags(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	t0 := time.Now().Add(-time.Hour)
	t1 := t0.Add(time.Minute)
	lines := make([]string, RetentionBatchSize)
	for i := range lines {
		lines[i] = "<134>Dec  1 12:00:00 host-a app: old"
	}
	addMessages(t, w, t0, lines...)
	addMessages(t, w, t1, "<134>Dec  1 12:01:00 host-a app: newer")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deleted, _, _, err := w.DeleteHostMessagesProgress(ctx, "host-a", false, func(int, int) { cancel() })
	if !errors.Is(err, context.Canceled) || deleted != RetentionBatchSize {
		t.Fatalf("deleted=%d err=%v", deleted, err)
	}
	assertHostTags(t, w.db, map[hostTagKey]hostTag{
		{"host-a", "app"}: {t1.UnixMilli(), t1.UnixMilli(), 1},
	})
}

func TestMigrationFillsHostTagsFromStoredMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "syslog.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	old := &Writer{}
	for v := 1; v <= 5; v++ {
		if _, err := db.Exec(old.getMigration(v)); err != nil {
			t.Fatal(err)
		}
	}
	for i, row := range []struct {
		host string
		tag  any
	}{
		{"hadersdorf", "mosquitto"}, {"hadersdorf", "mosquitto"}, {"hadersdorf", nil},
		{"hadersdorf", "smart-irrigation"}, {"poysbrunn", "knx2mqtt"},
	} {
		if _, err := db.Exec(`INSERT INTO messages (received_at, timestamp, hostname, tag, message, format)
			VALUES (?, ?, ?, ?, 'x', 'rfc3164')`, 1000+i, 1000+i, row.host, row.tag); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`PRAGMA application_id = 1346915416; PRAGMA user_version = 5`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	var log strings.Builder
	cfg := &config.Config{SyslogDBPath: path, SyslogDBFlushInterval: 3600000}
	w := New(cfg, &logging.Logger{Logger: slog.New(slog.NewTextHandler(&log, nil))})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	assertHostTags(t, w.db, map[hostTagKey]hostTag{
		{"hadersdorf", "mosquitto"}:        {1000, 1001, 2},
		{"hadersdorf", ""}:                 {1002, 1002, 1},
		{"hadersdorf", "smart-irrigation"}: {1003, 1003, 1},
		{"poysbrunn", "knx2mqtt"}:          {1004, 1004, 1},
	})
	if !strings.Contains(log.String(), "Host tags filled from stored messages") ||
		!strings.Contains(log.String(), "messages=5 hostTags=4") {
		t.Errorf("migration log:\n%s", log.String())
	}

	// The trigger and the writer keep the filled table up to date.
	addMessages(t, w, time.UnixMilli(2000), "<134>Dec  1 12:00:00 hadersdorf mosquitto: new")
	if _, _, err := w.DeleteHostMessages(context.Background(), "poysbrunn", true); err != nil {
		t.Fatal(err)
	}
	assertHostTags(t, w.db, nil)
}

func TestNewDatabaseHasEmptyHostTags(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	defer w.Stop()
	if n := countRows(t, w.db, "SELECT count(*) FROM host_tags"); n != 0 {
		t.Fatalf("host_tags: %d rows", n)
	}
}
