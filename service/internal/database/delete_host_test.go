// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package database

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/message"
)

// seedDeleteHostData writes messages and hosts entries of host-a and host-b
// through the writer and adds more history rows for host-a than one delete
// batch holds, spread over many buckets around the rows of host-b.
func seedDeleteHostData(t *testing.T, w *Writer, now time.Time) {
	t.Helper()
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: a1", now, ""))
	w.Add(message.Parse("<131>Dec  1 12:00:00 host-a app: a2", now, ""))
	w.Add(message.Parse("<134>Dec  1 12:00:00 host-b app: b1", now, ""))
	if _, err := w.Flush(); err != nil {
		t.Fatal(err)
	}

	tx, err := w.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	stmt, err := tx.Prepare(`INSERT INTO message_stats_history (bucket, hostname, severity, count) VALUES (?, ?, ?, 1)`)
	if err != nil {
		t.Fatal(err)
	}
	first := now.UnixMilli() - now.UnixMilli()%3600000 - 4000*3600000
	for i := int64(0); i < 3000; i++ {
		bucket := first + i*3600000
		for _, severity := range []int{-1, 6} {
			if _, err := stmt.Exec(bucket, "host-a", severity); err != nil {
				t.Fatal(err)
			}
		}
		if i%10 == 0 {
			if _, err := stmt.Exec(bucket, "host-b", 6); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func countRows(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRemoveHostDeletesItsStatsHistoryOnly(t *testing.T) {
	w, path := newWriterWithoutRetention(t, nil)
	seedDeleteHostData(t, w, time.Now())

	historyA := countRows(t, w.db, "SELECT count(*) FROM message_stats_history WHERE hostname = 'host-a'")
	if historyA <= RetentionBatchSize {
		t.Fatalf("history rows of host-a %d, want more than one batch (%d)", historyA, RetentionBatchSize)
	}
	before := historyStats(t, w.db)

	deleted, historyDeleted, err := w.DeleteHostMessages(context.Background(), "host-a", true)
	if err != nil {
		t.Fatalf("DeleteHostMessages: %v", err)
	}
	if deleted != 2 || historyDeleted != historyA {
		t.Fatalf("deleted=%d historyDeleted=%d, want 2 and %d", deleted, historyDeleted, historyA)
	}
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}

	db := openReadOnly(t, path)
	if n := countRows(t, db, "SELECT count(*) FROM message_stats_history WHERE hostname = 'host-a'"); n != 0 {
		t.Fatalf("history rows of host-a %d, want 0", n)
	}
	if n := countRows(t, db, "SELECT count(*) FROM hosts WHERE hostname = 'host-a'"); n != 0 {
		t.Fatalf("hosts entry of host-a still there")
	}
	want := map[statsKey]int64{}
	for k, v := range before {
		if k.hostname != "host-a" {
			want[k] = v
		}
	}
	if got := historyStats(t, db); !equalStats(got, want) {
		t.Fatalf("history of other hosts changed: %d rows, want %d", len(got), len(want))
	}
	if n := countRows(t, db, "SELECT count(*) FROM hosts WHERE hostname = 'host-b'"); n != 1 {
		t.Fatalf("hosts entry of host-b missing")
	}
}

func TestDeleteMessagesLeavesStatsHistoryUntouched(t *testing.T) {
	w, path := newWriterWithoutRetention(t, nil)
	seedDeleteHostData(t, w, time.Now())
	before := historyStats(t, w.db)

	deleted, historyDeleted, err := w.DeleteHostMessages(context.Background(), "host-a", false)
	if err != nil {
		t.Fatalf("DeleteHostMessages: %v", err)
	}
	if deleted != 2 || historyDeleted != 0 {
		t.Fatalf("deleted=%d historyDeleted=%d, want 2 and 0", deleted, historyDeleted)
	}
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}

	db := openReadOnly(t, path)
	if got := historyStats(t, db); !equalStats(got, before) {
		t.Fatalf("history changed: %d rows, want %d", len(got), len(before))
	}
	if n := countRows(t, db, "SELECT count(*) FROM messages WHERE hostname = 'host-a'"); n != 0 {
		t.Fatalf("messages of host-a %d, want 0", n)
	}
	if n := countRows(t, db, "SELECT count(*) FROM hosts WHERE hostname = 'host-a'"); n != 1 {
		t.Fatalf("hosts entry of host-a missing")
	}
	if n := countRows(t, db, "SELECT message_count FROM hosts WHERE hostname = 'host-a'"); n != 0 {
		t.Fatalf("host message_count=%d, want 0", n)
	}
}

func TestMessageAfterRemoveHostStartsNewHistory(t *testing.T) {
	w, path := newWriterWithoutRetention(t, nil)
	now := time.Now()
	seedDeleteHostData(t, w, now)

	if _, _, err := w.DeleteHostMessages(context.Background(), "host-a", true); err != nil {
		t.Fatalf("DeleteHostMessages: %v", err)
	}

	later := now.Add(time.Hour)
	w.Add(message.Parse("<134>Dec  1 13:00:00 host-a app: back", later, ""))
	if err := w.Stop(); err != nil {
		t.Fatal(err)
	}

	db := openReadOnly(t, path)
	hour := later.UnixMilli() - later.UnixMilli()%3600000
	got := map[statsKey]int64{}
	for k, v := range historyStats(t, db) {
		if k.hostname == "host-a" {
			got[k] = v
		}
	}
	if want := map[statsKey]int64{{hour, "host-a", 6}: 1}; !equalStats(got, want) {
		t.Fatalf("history of host-a %v, want %v", got, want)
	}
	if n := countRows(t, db, "SELECT message_count FROM hosts WHERE hostname = 'host-a'"); n != 1 {
		t.Fatalf("message_count of host-a %d, want 1", n)
	}
}

func TestCancelledHistoryDeletionKeepsCommittedCounts(t *testing.T) {
	w, _ := newWriterWithoutRetention(t, nil)
	defer w.Stop()
	seedDeleteHostData(t, w, time.Now())
	before := countRows(t, w.db, "SELECT count(*) FROM message_stats_history WHERE hostname = 'host-a'")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	deleted, history, _, err := w.DeleteHostMessagesProgress(ctx, "host-a", true, func(messages, history int) {
		if history > 0 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || deleted != 2 || history <= 0 || history >= before {
		t.Fatalf("partial history result: deleted=%d history=%d err=%v", deleted, history, err)
	}
	if remaining := countRows(t, w.db, "SELECT count(*) FROM message_stats_history WHERE hostname = 'host-a'"); remaining != before-history {
		t.Fatalf("remaining history=%d, want %d", remaining, before-history)
	}
	if countRows(t, w.db, "SELECT message_count FROM hosts WHERE hostname = 'host-a'") != 0 {
		t.Fatal("host count not reconciled after partial history deletion")
	}
}
