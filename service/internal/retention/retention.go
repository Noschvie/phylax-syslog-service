// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package retention deletes rotated log files and archives older than
// SYSLOG_LOG_RETENTION_DAYS (port of src/syslog/logRetention.js).
package retention

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/metrics"
	"github.com/noschvie/phylax-syslog-service/internal/schedule"
)

// Daily run at 00:30 local time, after the midnight rotation.
const (
	runHour   = 0
	runMinute = 30
)

// rotatedFilePattern matches rotated files <host>.<YYYY-MM-DD>[.<n>].log,
// their .zip archives and .zip.tmp archives left behind by a crash during
// compression. The active file <host>.log has no date and never matches.
var rotatedFilePattern = regexp.MustCompile(`\.(\d{4}-\d{2}-\d{2})(?:\.\d+)?\.log(?:\.zip(?:\.tmp)?)?$`)

// ErrorRecord describes the last failed cleanup.
type ErrorRecord struct {
	At      time.Time
	Message string
}

// Status is the state of the log retention, for health checks and metrics.
type Status struct {
	Enabled      bool
	LastRunAt    *time.Time
	LastError    *ErrorRecord // nil after a successful run
	RunsSuccess  uint64
	RunsFailure  uint64
	DeletedFiles uint64
}

// LogRetention deletes expired rotated files at startup and daily at 00:30.
type LogRetention struct {
	config *config.Config
	logger *logging.Logger

	mu           sync.Mutex
	running      bool
	lastRunAt    *time.Time
	lastError    *ErrorRecord
	runsSuccess  uint64
	runsFailure  uint64
	deletedFiles uint64

	stop chan struct{}
	done chan struct{}
}

// New creates a LogRetention; call Start to run it.
func New(cfg *config.Config, logger *logging.Logger) *LogRetention {
	return &LogRetention{config: cfg, logger: logger}
}

// Enabled reports whether SYSLOG_LOG_RETENTION_DAYS is greater than 0.
func (r *LogRetention) Enabled() bool {
	return r.config.SyslogLogRetentionDays > 0
}

// Start runs one cleanup now and schedules it daily at 00:30 local time.
func (r *LogRetention) Start() {
	if !r.Enabled() {
		r.logger.Info("Log retention disabled (SYSLOG_LOG_RETENTION_DAYS=0)")
		return
	}

	r.logger.Info("Log retention started",
		logging.Any("retentionDays", r.config.SyslogLogRetentionDays),
		logging.Any("schedule", fmt.Sprintf("daily %02d:%02d", runHour, runMinute)))

	r.RunSafely()

	r.stop = make(chan struct{})
	r.done = make(chan struct{})
	go r.loop()
}

// Stop ends the daily schedule.
func (r *LogRetention) Stop() {
	if r.stop == nil {
		return
	}
	close(r.stop)
	<-r.done
	r.stop = nil
	r.logger.Info("Log retention stopped")
}

func (r *LogRetention) loop() {
	defer close(r.done)
	for {
		timer := time.NewTimer(time.Until(NextRun(time.Now())))
		select {
		case <-r.stop:
			timer.Stop()
			return
		case <-timer.C:
			r.RunSafely()
		}
	}
}

// NextRun returns the next 00:30 local time after now.
func NextRun(now time.Time) time.Time {
	return schedule.NextDaily(now, runHour, runMinute)
}

// RunSafely runs one cleanup without overlapping runs and records the result.
func (r *LogRetention) RunSafely() {
	r.mu.Lock()
	if r.running {
		r.mu.Unlock()
		return
	}
	r.running = true
	r.mu.Unlock()

	deleted, err := r.Cleanup(time.Now())

	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	r.lastRunAt = &now
	r.running = false
	if err != nil {
		metrics.RetentionRuns.WithLabelValues("failure").Inc()
		r.runsFailure++
		r.lastError = &ErrorRecord{At: now, Message: err.Error()}
		r.logger.Error("Log retention cleanup failed", logging.Any("error", err))
		return
	}
	metrics.RetentionRuns.WithLabelValues("success").Inc()
	metrics.RetentionDeletedFiles.Add(float64(len(deleted)))
	r.runsSuccess++
	r.deletedFiles += uint64(len(deleted))
	r.lastError = nil
}

// Cleanup deletes rotated files whose date is older than the retention
// period. The age is taken from the date in the file name (the day the
// messages were received), not from the modification time. Returns the
// deleted file names.
func (r *LogRetention) Cleanup(now time.Time) ([]string, error) {
	if !r.Enabled() {
		return nil, nil
	}

	start := time.Now()
	cutoff := CutoffDate(now, r.config.SyslogLogRetentionDays)
	entries, err := os.ReadDir(r.config.SyslogLogDir)
	if err != nil {
		return nil, err
	}

	var deleted []string
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			continue
		}
		match := rotatedFilePattern.FindStringSubmatch(entry.Name())
		// Dates in YYYY-MM-DD compare correctly as strings
		if match == nil || match[1] >= cutoff {
			continue
		}
		if err := os.Remove(filepath.Join(r.config.SyslogLogDir, entry.Name())); err != nil {
			r.logger.Warn("Failed to delete expired file: "+entry.Name(), logging.Any("error", err))
			continue
		}
		deleted = append(deleted, entry.Name())
	}

	// Every run is logged, also without deletions, so the log shows that the
	// retention ran and how long it took
	msg := "No expired log files"
	if len(deleted) > 0 {
		msg = fmt.Sprintf("Deleted %d expired log files", len(deleted))
	}
	r.logger.Info(msg,
		logging.Any("count", len(deleted)),
		logging.Any("olderThan", cutoff),
		logging.Any("durationMs", durationMs(time.Since(start))))
	return deleted, nil
}

// CutoffDate returns the oldest date (YYYY-MM-DD, local time of now) that is
// still kept.
func CutoffDate(now time.Time, retentionDays int) string {
	return now.AddDate(0, 0, -retentionDays).Format("2006-01-02")
}

// Status returns the state of the log retention.
func (r *LogRetention) Status() Status {
	r.mu.Lock()
	defer r.mu.Unlock()
	return Status{
		Enabled:      r.Enabled(),
		LastRunAt:    r.lastRunAt,
		LastError:    r.lastError,
		RunsSuccess:  r.runsSuccess,
		RunsFailure:  r.runsFailure,
		DeletedFiles: r.deletedFiles,
	}
}

// durationMs returns d in milliseconds with microsecond precision, for log
// attributes (e.g. 0.412 instead of 0).
func durationMs(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}
