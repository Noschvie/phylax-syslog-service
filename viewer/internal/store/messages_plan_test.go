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

// Above indexThreshold estimated matches the backward walk is used again.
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
