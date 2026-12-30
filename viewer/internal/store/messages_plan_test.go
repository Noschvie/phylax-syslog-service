// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
	"time"
)

// queryPlan returns the EXPLAIN QUERY PLAN lines of the Messages query.
func queryPlan(t *testing.T, db *sql.DB, filter Filter, index string) string {
	t.Helper()
	query, args, _ := messagesQuery(filter, Cursor{}, 50, fixtureNow, index)
	return explain(t, db, query, args)
}

func explain(t *testing.T, db *sql.DB, query string, args []any) string {
	t.Helper()
	rows, err := db.Query("EXPLAIN QUERY PLAN "+query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, detail)
	}
	return strings.Join(lines, "\n")
}

func filterWith(change func(*Filter)) Filter {
	f := NoFilter()
	change(&f)
	return f
}

func TestMessageIndexChoice(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	db, err := s.conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		filter Filter
		want   string
	}{
		{"no filter", NoFilter(), ""},
		{"time range only", filterWith(func(f *Filter) { f.Since = 24 * time.Hour }), ""},
		{"facility only", filterWith(func(f *Filter) { f.Facility = 16 }), ""},
		{"errors", filterWith(func(f *Filter) { f.Since = 24 * time.Hour; f.MaxSeverity = ErrorSeverity }),
			"messages_severity_received_at"},
		{"host", filterWith(func(f *Filter) { f.Since = 15 * time.Minute; f.Host = "nas" }),
			"messages_hostname_received_at_severity"},
		{"host and errors", filterWith(func(f *Filter) { f.Host = "router"; f.MaxSeverity = 3 }),
			"messages_hostname_received_at_severity"},
		{"full-text search", filterWith(func(f *Filter) { f.MaxSeverity = 3; f.Text = "link" }), ""},
	}
	for _, c := range cases {
		if got := s.messageIndex(ctx, db, c.filter, fixtureNow); got != c.want {
			t.Errorf("%s: index %q, want %q", c.name, got, c.want)
		}
	}
}

// The plan with an index must not walk the messages table: that walk is what
// read the whole table for "errors in the last 24 h" (no SCAN messages).
func TestMessagesQueryPlan(t *testing.T) {
	s := openFixture(t)
	db, err := s.conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	errors := filterWith(func(f *Filter) { f.Since = 24 * time.Hour; f.MaxSeverity = ErrorSeverity })
	plan := queryPlan(t, db, errors, "messages_severity_received_at")
	if strings.Contains(plan, "SCAN messages") || !strings.Contains(plan, "COVERING INDEX messages_severity_received_at") {
		t.Errorf("errors via index:\n%s", plan)
	}

	host := filterWith(func(f *Filter) { f.Since = 15 * time.Minute; f.Host = "nas"; f.MaxSeverity = 3 })
	plan = queryPlan(t, db, host, "messages_hostname_received_at_severity")
	if strings.Contains(plan, "SCAN messages") || !strings.Contains(plan, "COVERING INDEX messages_hostname_received_at_severity") {
		t.Errorf("host via index:\n%s", plan)
	}
}

// Both ways of reading must return the same pages, including keyset paging.
func TestMessagesIndexMatchesWalk(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	db, err := s.conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	pageIDs := func(filter Filter, cursor Cursor, index string) []int64 {
		t.Helper()
		query, args, _ := messagesQuery(filter, cursor, 2, fixtureNow, index)
		rows, err := db.Query(query, args...)
		if err != nil {
			t.Fatal(err)
		}
		messages, err := scanMessages(rows)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, m := range messages {
			ids = append(ids, m.ID)
		}
		return ids
	}
	filters := map[string]Filter{
		"errors":           filterWith(func(f *Filter) { f.MaxSeverity = ErrorSeverity }),
		"errors last 1 h":  filterWith(func(f *Filter) { f.Since = time.Hour; f.MaxSeverity = ErrorSeverity }),
		"warnings, local0": filterWith(func(f *Filter) { f.MaxSeverity = 4; f.Facility = 16 }),
		"host nas":         filterWith(func(f *Filter) { f.Host = "nas" }),
		"host router 1 h":  filterWith(func(f *Filter) { f.Host = "router"; f.Since = time.Hour; f.MaxSeverity = 3 }),
	}
	for name, filter := range filters {
		index := "messages_severity_received_at"
		if filter.Host != "" {
			index = "messages_hostname_received_at_severity"
		}
		for _, cursor := range []Cursor{{}, {Before: 12}, {Before: 5}, {After: 3}, {After: 10}} {
			walk := pageIDs(filter, cursor, "")
			indexed := pageIDs(filter, cursor, index)
			if !slices.Equal(walk, indexed) {
				t.Errorf("%s %+v: walk %v, index %v", name, cursor, walk, indexed)
			}
		}
	}
}

// Above indexThreshold estimated matches the walk by id is used.
func TestMessageIndexThreshold(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	db, err := sql.Open("sqlite", s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// The stats triggers count the inserted messages per hour, host and severity.
	if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO messages (received_at, timestamp, hostname, severity, message, format)
		SELECT ?, ?, 'noisy', 3, 'error', 'rfc5424' FROM n`,
		indexThreshold+1, fixtureNow.Add(-time.Minute).UnixMilli(), fixtureNow.Add(-time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	conn, err := s.conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	errors := filterWith(func(f *Filter) { f.Since = time.Hour; f.MaxSeverity = ErrorSeverity })
	if got := s.messageIndex(ctx, conn, errors, fixtureNow); got != "" {
		t.Errorf("errors above threshold: index %q, want the walk", got)
	}
	quiet := filterWith(func(f *Filter) { f.Since = time.Hour; f.Host = "nas" })
	if got := s.messageIndex(ctx, conn, quiet, fixtureNow); got != "messages_hostname_received_at_severity" {
		t.Errorf("quiet host next to a noisy one: index %q", got)
	}
}

// The walk must stop after a page: no index that needs a sort, for the first
// page and for paging in both directions.
func TestWalkQueryPlan(t *testing.T) {
	s := openFixture(t)
	db, err := s.conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	host := filterWith(func(f *Filter) { f.Since = 24 * time.Hour; f.Host = "nas" })
	for _, cursor := range []Cursor{{}, {Before: 12}, {After: 3}} {
		query, args := walkQuery(host, cursor, 50, fixtureNow)
		plan := explain(t, db, query, args)
		if !strings.Contains(plan, "messages USING INTEGER PRIMARY KEY") ||
			strings.Contains(plan, "messages_hostname") || strings.Contains(plan, "TEMP B-TREE") {
			t.Errorf("walk %+v:\n%s", cursor, plan)
		}
	}
}

func TestWalkable(t *testing.T) {
	past := filterWith(func(f *Filter) { f.Until = fixtureNow.Add(-time.Hour) })
	cases := []struct {
		name   string
		filter Filter
		cursor Cursor
		want   bool
	}{
		{"open range", NoFilter(), Cursor{}, true},
		{"today", filterWith(func(f *Filter) { f.Until = fixtureNow.Add(time.Hour) }), Cursor{}, true},
		{"past day", past, Cursor{}, false},
		{"past day, second page", past, Cursor{Before: 12}, true},
		{"full-text search", filterWith(func(f *Filter) { f.Text = "link" }), Cursor{}, false},
	}
	for _, c := range cases {
		if got := walkable(c.filter, c.cursor, fixtureNow); got != c.want {
			t.Errorf("%s: walkable %v, want %v", c.name, got, c.want)
		}
	}
}

// Messages must return the same pages with and without the walk: for a chatty
// host, and for one that went silent more than walkRows messages ago, where
// the walk finds nothing.
func TestMessagesOfDenseHosts(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	db, err := sql.Open("sqlite", s.path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// A gap in the ids stands for the other messages, and the statistics are
	// raised by hand, so that a few rows are enough.
	var newest int64
	if err := db.QueryRow("SELECT max(id) FROM messages").Scan(&newest); err != nil {
		t.Fatal(err)
	}
	at := fixtureNow.Add(-time.Minute).UnixMilli()
	for i, host := range []string{"silent", "chatty"} {
		if _, err := db.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 100)
			INSERT INTO messages (id, received_at, timestamp, hostname, severity, message, format)
			SELECT ? + i, ?, ?, ?, 6, 'info', 'rfc5424' FROM n`,
			newest+int64(i)*(walkRows+200), at, at, host); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("UPDATE message_stats_hourly SET count = ? WHERE hostname IN ('silent', 'chatty')",
		indexThreshold+1); err != nil {
		t.Fatal(err)
	}
	conn, err := s.conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{"silent", "chatty"} {
		filter := filterWith(func(f *Filter) { f.Since = time.Hour; f.Host = host })
		if index := s.messageIndex(ctx, conn, filter, fixtureNow); index != "" {
			t.Fatalf("%s: index %q, want the walk", host, index)
		}
		var newest, oldest int64
		if err := conn.QueryRow("SELECT max(id), min(id) FROM messages WHERE hostname = ?", host).Scan(&newest, &oldest); err != nil {
			t.Fatal(err)
		}
		for _, cursor := range []Cursor{{}, {Before: newest - 10}, {Before: oldest + 3}, {After: oldest + 5}, {After: newest - 3}} {
			page, err := s.Messages(ctx, filter, cursor, 10, fixtureNow)
			if err != nil {
				t.Fatal(err)
			}
			query, args, order := messagesQuery(filter, cursor, 10, fixtureNow, "messages_hostname_received_at_severity")
			want, err := queryMessages(ctx, conn, query, args)
			if err != nil {
				t.Fatal(err)
			}
			want = want[:min(len(want), 10)]
			if order == "ASC" {
				slices.Reverse(want)
			}
			if !slices.Equal(page.Messages, want) {
				t.Errorf("%s %+v: got %d messages, want %d with other ids", host, cursor, len(page.Messages), len(want))
			}
		}
	}
}
