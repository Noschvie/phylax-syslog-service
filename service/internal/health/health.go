// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package health evaluates the health report for GET /health (port of
// src/health.js).
//
// Every check reports "ok", "degraded" or "fail". The overall status is the
// worst of them. Only "fail" makes the endpoint answer 503 (container
// unhealthy): the service cannot receive or store messages. "degraded" means
// it still works, but needs attention.
package health

import (
	"fmt"
	"math"
	"os"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/database"
	"github.com/noschvie/phylax-syslog-service/internal/retention"
	"github.com/noschvie/phylax-syslog-service/internal/writer"
)

// Check states, ordered from best to worst.
const (
	StatusOK       = "ok"
	StatusDegraded = "degraded"
	StatusFail     = "fail"
)

// CompressionBacklog is the compression queue length that is considered a
// backlog.
const CompressionBacklog = 50

// OverflowAttention is how long an overflow keeps the logger check degraded.
const OverflowAttention = time.Hour

var rank = map[string]int{StatusOK: 0, StatusDegraded: 1, StatusFail: 2}

// Check is one entry of the report.
type Check struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// Report is the JSON body of GET /health. The field set matches the Node.js
// implementation and viewer/internal/service.Health.
type Report struct {
	Status        string           `json:"status"`
	Version       string           `json:"version"`
	UptimeSeconds int64            `json:"uptimeSeconds"`
	Checks        map[string]Check `json:"checks"`
}

// Snapshot is the state of all components at one point in time.
type Snapshot struct {
	Ready bool // all components started

	UDPListening bool
	UDPPort      int

	LogDir        string
	FlushInterval time.Duration
	Storage       writer.StorageStatus
	Loggers       writer.LoggerStatus
	Retention     retention.Status
	Database      *database.HealthStatus // nil when SYSLOG_DB_ENABLED=false
}

func ok(format string, args ...any) Check {
	return Check{StatusOK, fmt.Sprintf(format, args...)}
}

func degraded(format string, args ...any) Check {
	return Check{StatusDegraded, fmt.Sprintf(format, args...)}
}

func fail(format string, args ...any) Check {
	return Check{StatusFail, fmt.Sprintf(format, args...)}
}

// Evaluate builds the health report from a snapshot.
func Evaluate(s Snapshot, version string, uptime time.Duration, now time.Time) Report {
	uptimeSeconds := int64(math.Round(uptime.Seconds()))
	if !s.Ready {
		return Report{
			Status:        StatusFail,
			Version:       version,
			UptimeSeconds: uptimeSeconds,
			Checks:        map[string]Check{"startup": fail("Service is starting")},
		}
	}

	checks := map[string]Check{
		"udp":         checkUDP(s),
		"storage":     checkStorage(s),
		"flush":       checkFlush(s, now),
		"compression": checkCompression(s),
		"retention":   checkRetention(s),
		"loggers":     checkLoggers(s, now),
		"database":    checkDatabase(s),
	}

	status := StatusOK
	for _, check := range checks {
		if rank[check.Status] > rank[status] {
			status = check.Status
		}
	}

	return Report{Status: status, Version: version, UptimeSeconds: uptimeSeconds, Checks: checks}
}

// HTTPStatus returns 503 for a failed report, otherwise 200.
func (r Report) HTTPStatus() int {
	if r.Status == StatusFail {
		return 503
	}
	return 200
}

func checkUDP(s Snapshot) Check {
	if !s.UDPListening {
		return fail("UDP socket is not listening")
	}
	return ok("Listening on UDP port %d", s.UDPPort)
}

func checkStorage(s Snapshot) Check {
	if err := checkWritableDir(s.LogDir); err != nil {
		return fail("Log directory %s is not writable: %s", s.LogDir, err)
	}
	if errs := s.Storage.WriteErrors; len(errs) > 0 {
		return fail("%d log file(s) cannot be written, e.g. %s: %s", len(errs), errs[0].Name, errs[0].Message)
	}
	return ok("Log directory %s is writable", s.LogDir)
}

func checkFlush(s Snapshot, now time.Time) Check {
	// A flush that does not finish (e.g. hanging storage) or a stopped timer
	maxAge := 3*s.FlushInterval + 10*time.Second
	if s.Storage.LastFlushAt == nil {
		return ok("Waiting for the first flush")
	}
	age := now.Sub(*s.Storage.LastFlushAt)
	if age > maxAge {
		return fail("No completed flush for %d s", roundSeconds(age))
	}
	return ok("Last flush %d s ago", roundSeconds(age))
}

func checkCompression(s Snapshot) Check {
	queue := s.Storage.CompressionQueueLength
	failure := s.Storage.LastCompressionFailure
	success := s.Storage.LastCompressionSuccessAt
	if failure != nil && (success == nil || failure.At.After(*success)) {
		return degraded("Last compression failed (%s): %s", failure.File, failure.Message)
	}
	if queue > CompressionBacklog {
		return degraded("%d files waiting for compression", queue)
	}
	return ok("%d files waiting for compression", queue)
}

func checkRetention(s Snapshot) Check {
	r := s.Retention
	if !r.Enabled {
		return ok("Disabled (SYSLOG_LOG_RETENTION_DAYS=0)")
	}
	if r.LastError != nil {
		return degraded("Last cleanup failed: %s", r.LastError.Message)
	}
	if r.LastRunAt == nil {
		return ok("First cleanup pending")
	}
	return ok("Last cleanup %s", isoTime(*r.LastRunAt))
}

func checkLoggers(s Snapshot, now time.Time) Check {
	l := s.Loggers
	if l.LastOverflowAt != nil && now.Sub(*l.LastOverflowAt) < OverflowAttention {
		return degraded("Logger limit reached (%d/%d), new hosts are written to %s.log",
			l.Active, l.Max, writer.OverflowLoggerName)
	}
	return ok("%d/%d loggers active", l.Active, l.Max)
}

func checkDatabase(s Snapshot) Check {
	db := s.Database
	if db == nil {
		return ok("Disabled (SYSLOG_DB_ENABLED=false)")
	}
	if !db.IsOpen {
		return fail("Database %s is not open", db.Path)
	}
	if db.LastWriteError != nil {
		return fail("Writing to the database fails: %s", db.LastWriteError.Message)
	}
	if db.LastRetentionError != nil {
		return degraded("Last database cleanup failed: %s", db.LastRetentionError.Message)
	}
	return ok("%s, %d messages pending", FormatBytes(db.SizeBytes), db.PendingRows)
}

// checkWritableDir reports whether dir exists, is a directory and is
// writable for the service user (like fs.accessSync with W_OK in Node.js).
func checkWritableDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("not a directory")
	}
	return accessWritable(dir)
}

// FormatBytes formats a size like the Node.js health check: MB with one
// decimal from 1 MiB, otherwise whole KB.
func FormatBytes(bytes int64) string {
	if bytes >= 1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(bytes)/1024/1024)
	}
	return fmt.Sprintf("%d KB", int64(math.Round(float64(bytes)/1024)))
}

func roundSeconds(d time.Duration) int64 {
	return int64(math.Round(d.Seconds()))
}

// isoTime formats like JavaScript's Date.toISOString().
func isoTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}
