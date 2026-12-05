// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package retention

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
)

func newTestRetention(t *testing.T, days int) (*LogRetention, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := &config.Config{SyslogLogDir: dir, SyslogLogRetentionDays: days}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return New(cfg, log), dir
}

func touch(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

func TestCleanupDeletesOnlyExpiredRotatedFiles(t *testing.T) {
	r, dir := newTestRetention(t, 30)
	now := time.Date(2026, 12, 1, 0, 30, 0, 0, time.Local)

	expired := []string{
		"host.2026-10-31.log",
		"host.2026-10-31.1.log",
		"host.2026-10-31.2.log.zip",
		"other.2026-01-15.log.zip",
		"host.2026-10-30.log.zip.tmp", // left behind by a crash during compression
	}
	kept := []string{
		"host.log",                  // active file
		"host.2026-11-01.log",       // exactly at the cutoff
		"host.2026-11-30.1.log.zip", // recent
		"_overflow.log",
		"notes.txt",
		"host.2026-10-31.log.tmp", // not a rotated file
	}
	touch(t, dir, expired...)
	touch(t, dir, kept...)
	// A directory with a matching name is never deleted
	if err := os.Mkdir(filepath.Join(dir, "dir.2020-01-01.log"), 0o755); err != nil {
		t.Fatal(err)
	}

	deleted, err := r.Cleanup(now)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(deleted)
	want := slices.Clone(expired)
	slices.Sort(want)
	if !slices.Equal(deleted, want) {
		t.Fatalf("deleted %v, want %v", deleted, want)
	}
	for _, name := range expired {
		if exists(dir, name) {
			t.Errorf("%s should be deleted", name)
		}
	}
	for _, name := range append(kept, "dir.2020-01-01.log") {
		if !exists(dir, name) {
			t.Errorf("%s must be kept", name)
		}
	}
}

func TestAgeComesFromFileNameNotModTime(t *testing.T) {
	r, dir := newTestRetention(t, 7)
	touch(t, dir, "host.2020-01-01.log")
	// Freshly written, but dated far in the past
	if _, err := r.Cleanup(time.Now()); err != nil {
		t.Fatal(err)
	}
	if exists(dir, "host.2020-01-01.log") {
		t.Fatal("file with an old date in its name must be deleted despite a recent mtime")
	}
}

func TestZeroDaysKeepsEverything(t *testing.T) {
	r, dir := newTestRetention(t, 0)
	touch(t, dir, "host.2000-01-01.log.zip")
	r.Start()
	r.Stop()
	if !exists(dir, "host.2000-01-01.log.zip") {
		t.Fatal("SYSLOG_LOG_RETENTION_DAYS=0 must keep everything")
	}
	if r.Status().Enabled || r.Status().LastRunAt != nil {
		t.Fatalf("unexpected status %+v", r.Status())
	}
}

func TestStartRunsImmediatelyAndRecordsStatus(t *testing.T) {
	r, dir := newTestRetention(t, 1)
	touch(t, dir, "host.2000-01-01.log", "host.2000-01-02.log.zip")
	r.Start()
	defer r.Stop()

	status := r.Status()
	if !status.Enabled || status.LastRunAt == nil || status.LastError != nil {
		t.Fatalf("unexpected status %+v", status)
	}
	if status.RunsSuccess != 1 || status.DeletedFiles != 2 {
		t.Fatalf("unexpected counters %+v", status)
	}
}

func TestFailedRunIsRecorded(t *testing.T) {
	r, dir := newTestRetention(t, 1)
	r.config.SyslogLogDir = filepath.Join(dir, "missing")
	r.RunSafely()
	status := r.Status()
	if status.LastError == nil || status.RunsFailure != 1 || status.LastRunAt == nil {
		t.Fatalf("failure not recorded: %+v", status)
	}

	// A successful run clears the error
	r.config.SyslogLogDir = dir
	r.RunSafely()
	if r.Status().LastError != nil {
		t.Fatal("lastError must be cleared after a successful run")
	}
}

func TestNextRun(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	cases := []struct{ now, want time.Time }{
		{time.Date(2026, 12, 1, 0, 0, 0, 0, loc), time.Date(2026, 12, 1, 0, 30, 0, 0, loc)},
		{time.Date(2026, 12, 1, 0, 30, 0, 0, loc), time.Date(2026, 12, 2, 0, 30, 0, 0, loc)},
		{time.Date(2026, 12, 31, 13, 0, 0, 0, loc), time.Date(2027, 1, 1, 0, 30, 0, 0, loc)},
	}
	for _, c := range cases {
		if got := NextRun(c.now); !got.Equal(c.want) {
			t.Errorf("NextRun(%v) = %v, want %v", c.now, got, c.want)
		}
	}
}

func TestCutoffDate(t *testing.T) {
	now := time.Date(2026, 3, 1, 10, 0, 0, 0, time.Local)
	if got := CutoffDate(now, 1); got != "2026-02-28" {
		t.Fatalf("got %s", got)
	}
}

// logLines returns the JSON log records written to buf.
func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal(line, &rec); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		lines = append(lines, rec)
	}
	return lines
}

func TestCleanupLogsEveryRunWithDuration(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files []string
		msg   string
		count float64
	}{
		{"without deletions", []string{"host.2026-11-30.log"}, "No expired log files", 0},
		{"with deletions", []string{"host.2020-01-01.log", "host.2020-01-02.log.zip"}, "Deleted 2 expired log files", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, dir := newTestRetention(t, 7)
			var buf bytes.Buffer
			// Info level as in production: the run must not be hidden at debug
			r.logger = &logging.Logger{Logger: slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo}))}
			touch(t, dir, tc.files...)

			if _, err := r.Cleanup(time.Date(2026, 12, 1, 0, 30, 0, 0, time.Local)); err != nil {
				t.Fatal(err)
			}

			lines := logLines(t, &buf)
			if len(lines) != 1 {
				t.Fatalf("got %d log lines, want 1: %s", len(lines), buf.String())
			}
			rec := lines[0]
			if rec["level"] != "INFO" || rec["msg"] != tc.msg {
				t.Fatalf("level=%v msg=%q, want INFO %q", rec["level"], rec["msg"], tc.msg)
			}
			if rec["count"] != tc.count || rec["olderThan"] != "2026-11-24" {
				t.Fatalf("count=%v olderThan=%v", rec["count"], rec["olderThan"])
			}
			if d, ok := rec["durationMs"].(float64); !ok || d < 0 {
				t.Fatalf("durationMs=%v, want a number >= 0", rec["durationMs"])
			}
		})
	}
}
