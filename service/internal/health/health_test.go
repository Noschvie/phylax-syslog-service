// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package health

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/database"
	"github.com/noschvie/phylax-syslog-service/internal/retention"
	"github.com/noschvie/phylax-syslog-service/internal/writer"
)

var now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) *time.Time {
	t := now.Add(d)
	return &t
}

// healthy returns a snapshot in which every check is ok.
func healthy(t *testing.T) Snapshot {
	return Snapshot{
		Ready:         true,
		UDPListening:  true,
		UDPPort:       514,
		LogDir:        t.TempDir(),
		FlushInterval: 5 * time.Second,
		Storage:       writer.StorageStatus{LastFlushAt: at(-2 * time.Second)},
		Loggers:       writer.LoggerStatus{Active: 3, Max: 1000},
		Retention:     retention.Status{Enabled: true, LastRunAt: at(-time.Hour)},
		Database:      &database.HealthStatus{Path: "/db", IsOpen: true, SizeBytes: 3 * 1024 * 1024, PendingRows: 7},
	}
}

func evaluate(s Snapshot) Report {
	return Evaluate(s, "test", 90*time.Second, now)
}

func TestHealthyReport(t *testing.T) {
	r := evaluate(healthy(t))
	if r.Status != StatusOK || r.HTTPStatus() != 200 || r.Version != "test" || r.UptimeSeconds != 90 {
		t.Fatalf("unexpected report %+v", r)
	}
	for _, name := range []string{"udp", "storage", "flush", "compression", "retention", "loggers", "database"} {
		if r.Checks[name].Status != StatusOK {
			t.Errorf("check %s = %+v", name, r.Checks[name])
		}
	}
	if got := r.Checks["database"].Message; got != "3.0 MB, 7 messages pending" {
		t.Errorf("database message %q", got)
	}
	if got := r.Checks["udp"].Message; got != "Listening on UDP port 514" {
		t.Errorf("udp message %q", got)
	}
}

func TestStartup(t *testing.T) {
	s := healthy(t)
	s.Ready = false
	r := evaluate(s)
	if r.Status != StatusFail || r.HTTPStatus() != 503 || len(r.Checks) != 1 || r.Checks["startup"].Status != StatusFail {
		t.Fatalf("unexpected report %+v", r)
	}
}

func TestChecks(t *testing.T) {
	cases := []struct {
		name    string
		modify  func(*Snapshot)
		check   string
		status  string
		message string // substring
	}{
		{"udp not listening", func(s *Snapshot) { s.UDPListening = false }, "udp", StatusFail, "not listening"},
		{"log dir missing", func(s *Snapshot) { s.LogDir = filepath.Join(s.LogDir, "gone") }, "storage", StatusFail, "is not writable"},
		{"write error", func(s *Snapshot) {
			s.Storage.WriteErrors = []writer.LoggerWriteError{{Name: "h1", Message: "disk full"}, {Name: "h2", Message: "x"}}
		}, "storage", StatusFail, "2 log file(s) cannot be written, e.g. h1: disk full"},
		{"no flush yet", func(s *Snapshot) { s.Storage.LastFlushAt = nil }, "flush", StatusOK, "Waiting for the first flush"},
		{"flush stuck", func(s *Snapshot) { s.Storage.LastFlushAt = at(-26 * time.Second) }, "flush", StatusFail, "No completed flush for 26 s"},
		{"compression failed", func(s *Snapshot) {
			s.Storage.LastCompressionFailure = &writer.CompressionFailure{At: now, File: "h.2026-11-30.log", Message: "boom"}
		}, "compression", StatusDegraded, "Last compression failed (h.2026-11-30.log): boom"},
		{"compression recovered", func(s *Snapshot) {
			s.Storage.LastCompressionFailure = &writer.CompressionFailure{At: now.Add(-time.Minute), File: "f", Message: "boom"}
			s.Storage.LastCompressionSuccessAt = at(0)
		}, "compression", StatusOK, "0 files waiting"},
		{"compression backlog", func(s *Snapshot) { s.Storage.CompressionQueueLength = 51 }, "compression", StatusDegraded, "51 files waiting"},
		{"retention disabled", func(s *Snapshot) { s.Retention = retention.Status{} }, "retention", StatusOK, "Disabled (SYSLOG_LOG_RETENTION_DAYS=0)"},
		{"retention pending", func(s *Snapshot) { s.Retention.LastRunAt = nil }, "retention", StatusOK, "First cleanup pending"},
		{"retention failed", func(s *Snapshot) {
			s.Retention.LastError = &retention.ErrorRecord{At: now, Message: "denied"}
		}, "retention", StatusDegraded, "Last cleanup failed: denied"},
		{"retention iso time", func(s *Snapshot) {}, "retention", StatusOK, "Last cleanup 2026-12-01T11:00:00.000Z"},
		{"recent overflow", func(s *Snapshot) { s.Loggers.LastOverflowAt = at(-59 * time.Minute) }, "loggers", StatusDegraded, "Logger limit reached (3/1000), new hosts are written to _overflow.log"},
		{"old overflow", func(s *Snapshot) { s.Loggers.LastOverflowAt = at(-61 * time.Minute) }, "loggers", StatusOK, "3/1000 loggers active"},
		{"database disabled", func(s *Snapshot) { s.Database = nil }, "database", StatusOK, "Disabled (SYSLOG_DB_ENABLED=false)"},
		{"database closed", func(s *Snapshot) { s.Database.IsOpen = false }, "database", StatusFail, "Database /db is not open"},
		{"database write error", func(s *Snapshot) {
			s.Database.LastWriteError = &database.ErrorRecord{Message: "locked"}
		}, "database", StatusFail, "Writing to the database fails: locked"},
		{"database retention error", func(s *Snapshot) {
			s.Database.LastRetentionError = &database.ErrorRecord{Message: "busy"}
		}, "database", StatusDegraded, "Last database cleanup failed: busy"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := healthy(t)
			c.modify(&s)
			r := evaluate(s)
			check := r.Checks[c.check]
			if check.Status != c.status || !strings.Contains(check.Message, c.message) {
				t.Fatalf("%s = %+v, want %s containing %q", c.check, check, c.status, c.message)
			}
			// The overall status is the worst check
			if r.Status != c.status {
				t.Fatalf("overall status %s, want %s", r.Status, c.status)
			}
			wantHTTP := 200
			if c.status == StatusFail {
				wantHTTP = 503
			}
			if r.HTTPStatus() != wantHTTP {
				t.Fatalf("HTTP %d, want %d", r.HTTPStatus(), wantHTTP)
			}
		})
	}
}

func TestFormatBytes(t *testing.T) {
	cases := map[int64]string{0: "0 KB", 1536: "2 KB", 1024 * 1024: "1.0 MB", 5*1024*1024 + 512*1024: "5.5 MB"}
	for in, want := range cases {
		if got := FormatBytes(in); got != want {
			t.Errorf("FormatBytes(%d) = %q, want %q", in, got, want)
		}
	}
}
