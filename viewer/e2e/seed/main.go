// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command seed prepares the message database for the browser tests.
//
//	seed prepare <fixture.db> <target.db>   copy the contract fixture and move
//	                                        its times so the newest message is
//	                                        one minute old
//	seed demo <fixture.db> <target.db>      invented messages of 14 days for
//	                                        the README screenshots (demo.go)
//	seed insert <target.db> <host> <severity> <text>
//	                                        add a message as the service would
//
// Test tool only; not part of the image.
package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	_ "modernc.org/sqlite"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 3 && args[0] == "prepare":
		return prepare(args[1], args[2])
	case len(args) == 3 && args[0] == "demo":
		return demo(args[1], args[2])
	case (len(args) == 5 || len(args) == 6) && args[0] == "insert":
		// insert <target> <host> <severity> <text> [tag]: tag defaults to e2e
		severity, err := strconv.Atoi(args[3])
		if err != nil {
			return err
		}
		tag := "e2e"
		if len(args) == 6 {
			tag = args[5]
		}
		return insert(args[1], args[2], severity, args[4], tag)
	case len(args) == 5 && args[0] == "burst":
		// burst <target> <host> <count> <seconds>: count messages spread
		// evenly over the given time, for the live view's load test (F-2).
		count, err := strconv.Atoi(args[3])
		if err != nil {
			return err
		}
		seconds, err := strconv.ParseFloat(args[4], 64)
		if err != nil {
			return err
		}
		step := time.Duration(seconds * float64(time.Second) / float64(max(count, 1)))
		start := time.Now()
		for i := range count {
			if err := insert(args[1], args[2], 6, fmt.Sprintf("E2E burst %d", i), "e2e"); err != nil {
				return err
			}
			time.Sleep(time.Until(start.Add(time.Duration(i+1) * step)))
		}
		return nil
	default:
		return fmt.Errorf("usage: seed prepare <fixture> <target> | seed demo <fixture> <target> | seed insert <target> <host> <severity> <text> [tag] | seed burst <target> <host> <count> <seconds>")
	}
}

func open(path string) (*sql.DB, error) {
	return sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
}

func prepare(fixture, target string) error {
	data, err := os.ReadFile(fixture)
	if err != nil {
		return fmt.Errorf("%w (run `npm run fixture:db` in the repository root)", err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		os.Remove(target + suffix)
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return err
	}
	db, err := open(target)
	if err != nil {
		return err
	}
	defer db.Close()
	var newest int64
	if err := db.QueryRow("SELECT max(received_at) FROM messages").Scan(&newest); err != nil {
		return err
	}
	shift := time.Now().Add(-time.Minute).UnixMilli() - newest
	for _, statement := range []string{
		"UPDATE messages SET received_at = received_at + ?, timestamp = timestamp + ?",
		"UPDATE hosts SET first_seen = first_seen + ?, last_seen = last_seen + ?",
		"UPDATE host_tags SET first_seen = first_seen + ?, last_seen = last_seen + ?",
	} {
		if _, err := db.Exec(statement, shift, shift); err != nil {
			return err
		}
	}
	// message_stats_history has no update trigger (it keeps the counts of
	// deleted messages), so its buckets move separately: by whole hours, as
	// a bucket starts at a full hour, chosen so the bucket of the newest
	// message matches its moved reception time. Through negative values, so
	// no bucket meets one that has not moved yet (primary key).
	const hourMs = int64(time.Hour / time.Millisecond)
	bucketShift := (newest+shift)/hourMs*hourMs - newest/hourMs*hourMs
	if _, err := db.Exec("UPDATE message_stats_history SET bucket = -(bucket + ?)", bucketShift); err != nil {
		return err
	}
	_, err = db.Exec("UPDATE message_stats_history SET bucket = -bucket")
	return err
}

func insert(target, host string, severity int, text, tag string) error {
	db, err := open(target)
	if err != nil {
		return err
	}
	defer db.Close()
	now := time.Now().UnixMilli()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO messages (received_at, timestamp, sender, hostname, facility, severity, tag, message, format)
		VALUES (?, ?, '192.168.1.99', ?, 1, ?, ?, ?, 'rfc3164')`, now, now, host, severity, tag, text); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO hosts (hostname, sender, first_seen, last_seen, message_count, last_severity)
		VALUES (?, '192.168.1.99', ?, ?, 1, ?)
		ON CONFLICT (hostname) DO UPDATE SET last_seen = excluded.last_seen,
		  message_count = message_count + 1, last_severity = excluded.last_severity`, host, now, now, severity); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO host_tags (hostname, tag, first_seen, last_seen, message_count)
		VALUES (?, ?, ?, ?, 1)
		ON CONFLICT (hostname, tag) DO UPDATE SET last_seen = excluded.last_seen,
		  message_count = message_count + 1`, host, tag, now, now); err != nil {
		return err
	}
	return tx.Commit()
}
