// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package fixture

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/database"
)

type dump struct {
	ApplicationID, SchemaVersion int
	Messages, Hosts              [][]any
	Formats                      map[string]int
}

func rows(t *testing.T, db *sql.DB, query string) [][]any {
	t.Helper()
	r, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	cols, _ := r.Columns()
	var out [][]any
	for r.Next() {
		values := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range values {
			ptrs[i] = &values[i]
		}
		if err := r.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		for i, v := range values {
			if b, ok := v.([]byte); ok {
				values[i] = string(b)
			}
		}
		out = append(out, values)
	}
	return out
}

func read(t *testing.T, path string) dump {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var d dump
	db.QueryRow("PRAGMA application_id").Scan(&d.ApplicationID)
	db.QueryRow("PRAGMA user_version").Scan(&d.SchemaVersion)
	d.Messages = rows(t, db, "SELECT * FROM messages ORDER BY id")
	d.Hosts = rows(t, db, "SELECT * FROM hosts ORDER BY hostname")
	d.Formats = map[string]int{}
	for _, row := range rows(t, db, "SELECT format, count(*) FROM messages GROUP BY format") {
		d.Formats[row[0].(string)] = int(row[1].(int64))
	}
	return d
}

func TestFixtureContainsTheDocumentedContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "syslog.db")
	if err := Create(path); err != nil {
		t.Fatal(err)
	}
	d := read(t, path)

	if d.ApplicationID != database.ApplicationID || d.SchemaVersion != database.SchemaVersion {
		t.Fatalf("application_id %#x, user_version %d", d.ApplicationID, d.SchemaVersion)
	}
	if len(d.Messages) != Summary.Messages || len(d.Hosts) != Summary.Hosts {
		t.Fatalf("%d messages, %d hosts", len(d.Messages), len(d.Hosts))
	}
	if !reflect.DeepEqual(d.Formats, Summary.Formats) {
		t.Fatalf("formats %v", d.Formats)
	}
	// ids follow reception time (column 1: received_at)
	times := make([]int64, len(d.Messages))
	for i, row := range d.Messages {
		times[i] = row[1].(int64)
	}
	if !sort.SliceIsSorted(times, func(i, j int) bool { return times[i] < times[j] }) {
		t.Fatalf("received_at not in id order: %v", times)
	}
	// The fallback message is stored under its sender address
	found := false
	for _, row := range d.Hosts {
		if row[0] == "192.168.1.30" {
			found = true
		}
	}
	if !found {
		t.Fatal("fallback host 192.168.1.30 missing")
	}
}

func TestFixtureIsIdenticalInEveryTimeZone(t *testing.T) {
	previous := time.Local
	defer func() { time.Local = previous }()

	var dumps []dump
	for _, zone := range []string{"Europe/Vienna", "America/New_York"} {
		loc, err := time.LoadLocation(zone)
		if err != nil {
			t.Skip("no zoneinfo")
		}
		time.Local = loc
		path := filepath.Join(t.TempDir(), fmt.Sprintf("%d.db", len(dumps)))
		if err := Create(path); err != nil {
			t.Fatal(err)
		}
		if time.Local != loc {
			t.Fatal("Create must restore time.Local")
		}
		dumps = append(dumps, read(t, path))
	}
	if !reflect.DeepEqual(dumps[0], dumps[1]) {
		t.Fatal("fixture depends on the local time zone")
	}
}
