package writer

import (
	"archive/zip"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/metrics"
)

// getNowWithTestOffset returns current time, adjusted by PHYLAX_TEST_NOW_OFFSET if set (in milliseconds).
// First tries to read from a .test-now-offset file in the current directory (for dynamic updates),
// then falls back to environment variable.
func getNowWithTestOffset() time.Time {
	now := time.Now()

	// Try to read from file first (for dynamic test updates)
	locations := []string{
		".test-now-offset",
		"./.test-now-offset",
	}

	for _, loc := range locations {
		if data, err := os.ReadFile(loc); err == nil {
			if offsetStr := strings.TrimSpace(string(data)); offsetStr != "" {
				if offset, err := strconv.Atoi(offsetStr); err == nil {
					return now.Add(time.Duration(offset) * time.Millisecond)
				}
			}
		}
	}

	// Fall back to environment variable
	if offsetStr, exists := os.LookupEnv("PHYLAX_TEST_NOW_OFFSET"); exists {
		if offset, err := strconv.Atoi(offsetStr); err == nil {
			return now.Add(time.Duration(offset) * time.Millisecond)
		}
	}

	return now
}

// OverflowLoggerName is the shared logger for hosts that arrive while
// SYSLOG_MAX_LOGGERS is reached.
const OverflowLoggerName = "_overflow"

// MaxBufferedLines is the maximum number of lines a logger keeps after
// repeated write errors; older lines are dropped (same as Node.js).
const MaxBufferedLines = 100000

// overflowWarningInterval is the minimum time between two "logger limit
// reached" warnings.
const overflowWarningInterval = 60 * time.Second

// unsafeNameChars matches every character that must not appear in a log file
// name (same rule as the Node.js implementation).
var unsafeNameChars = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

// errLoggerReleased is returned by HostLogger.Write when the logger was
// released concurrently; the caller retries with a new logger.
var errLoggerReleased = errors.New("host logger released")

// SanitizeName turns a hostname into a safe file name: every character other
// than letters, digits, dot, underscore and hyphen becomes "_". This prevents
// path traversal through spoofed hostnames. An empty name becomes "unknown".
func SanitizeName(name string) string {
	if name == "" {
		name = "unknown"
	}
	return unsafeNameChars.ReplaceAllString(name, "_")
}

// ErrorRecord describes the last failure of an operation.
type ErrorRecord struct {
	At      time.Time
	Message string
}

// CompressionFailure describes the last failed compression.
type CompressionFailure struct {
	At      time.Time
	File    string
	Message string
}

// LoggerWriteError is a logger whose last write to its file failed.
type LoggerWriteError struct {
	Name    string
	Message string
}

// StorageStatus is the state of writing, flushing and compressing, for
// health checks and metrics.
type StorageStatus struct {
	LastFlushAt              *time.Time          // last completed flush, nil before the first one
	WriteErrors              []LoggerWriteError  // loggers whose last write failed
	CompressionQueueLength   int                 // rotated files waiting for compression
	LastCompressionFailure   *CompressionFailure // nil if none since start
	LastCompressionSuccessAt *time.Time          // nil if none since start
}

// LoggerStatus is the state of the logger limit, for health checks and metrics.
type LoggerStatus struct {
	Active           int        // hosts with their own logger
	Max              int        // SYSLOG_MAX_LOGGERS
	OverflowMessages uint64     // messages written to _overflow.log since start
	Released         uint64     // loggers released after SYSLOG_LOGGER_IDLE_TIMEOUT since start
	LastOverflowAt   *time.Time // last message routed to _overflow.log, nil if none
}

// FileWriter handles writing syslog messages to files with rotation and compression.
type FileWriter struct {
	config           *config.Config
	logger           *logging.Logger
	logDir           string
	loggers          map[string]*HostLogger // sanitized hostname -> logger
	overflowLogger   *HostLogger            // created when SYSLOG_MAX_LOGGERS is reached
	loggersMutex     sync.RWMutex
	isStopped        bool
	rotationTicker   *time.Ticker
	compressionQueue chan string   // file paths to compress
	compressionDone  chan struct{} // closed when the compression worker has finished

	// Flush and compression state (guarded by statusMutex)
	statusMutex              sync.Mutex
	lastFlushAt              time.Time
	lastCompressionFailure   *CompressionFailure
	lastCompressionSuccessAt time.Time

	// Logger limit state (guarded by loggersMutex)
	overflowMessages      uint64 // since the last warning
	overflowMessagesTotal uint64
	releasedTotal         uint64
	lastOverflowAt        time.Time
	lastOverflowWarningAt time.Time
}

// HostLogger handles writing for a single hostname.
type HostLogger struct {
	hostname       string
	logFilePath    string
	config         *config.Config
	logger         *logging.Logger
	file           *os.File
	buffer         []string
	bufferBytes    int
	lastRotateDate time.Time
	lastRotateTime time.Time
	currentSize    int64
	lastActivityAt time.Time    // last Write, for SYSLOG_LOGGER_IDLE_TIMEOUT
	lastWriteError *ErrorRecord // last failed flush, nil after a successful one
	released       bool         // closed by the idle check; Write must not be used anymore
	mutex          sync.Mutex
	onRotate       func(string) // callback for rotation
}

// New creates a new FileWriter.
func New(cfg *config.Config, logger *logging.Logger) *FileWriter {
	return &FileWriter{
		config:           cfg,
		logger:           logger,
		logDir:           cfg.SyslogLogDir,
		loggers:          make(map[string]*HostLogger),
		compressionQueue: make(chan string, 100),
		compressionDone:  make(chan struct{}),
	}
}

// Start initializes the file writer and compression worker.
func (fw *FileWriter) Start() error {
	if err := os.MkdirAll(fw.logDir, 0755); err != nil {
		return fmt.Errorf("failed to create log directory: %w", err)
	}

	// Start rotation ticker (checks at midnight)
	fw.rotationTicker = time.NewTicker(1 * time.Minute)
	go fw.rotationLoop()

	// Start compression worker
	go fw.compressionWorker()

	fw.logger.Info("file writer started", logging.Any("logDir", fw.logDir))
	return nil
}

// WriteMessage writes a formatted syslog message for a hostname.
func (fw *FileWriter) WriteMessage(hostname string, formattedLine string) error {
	if fw.isStopped {
		return fmt.Errorf("file writer stopped")
	}

	key := SanitizeName(hostname)
	for {
		hl := fw.getOrCreateHostLogger(key)
		err := hl.Write(formattedLine)
		if !errors.Is(err, errLoggerReleased) {
			return err
		}
		// Released by the idle check between lookup and write: the next
		// lookup creates a new logger that reopens the same file.
	}
}

// Flush writes all buffered messages to disk, then releases loggers of hosts
// that sent nothing for SYSLOG_LOGGER_IDLE_TIMEOUT.
func (fw *FileWriter) Flush() error {
	var lastErr error
	for _, hl := range fw.allLoggers() {
		if err := hl.Flush(); err != nil {
			lastErr = err
		}
	}
	fw.statusMutex.Lock()
	fw.lastFlushAt = time.Now()
	fw.statusMutex.Unlock()
	fw.releaseIdleLoggers(time.Now())
	return lastErr
}

// BufferedLines returns the number of lines received but not yet written.
func (fw *FileWriter) BufferedLines() int {
	total := 0
	for _, hl := range fw.allLoggers() {
		total += hl.bufferedLines()
	}
	return total
}

// StorageStatus returns the state of writing, flushing and compressing.
func (fw *FileWriter) StorageStatus() StorageStatus {
	var status StorageStatus
	for _, hl := range fw.allLoggers() {
		if msg := hl.lastWriteErrorMessage(); msg != "" {
			status.WriteErrors = append(status.WriteErrors, LoggerWriteError{Name: hl.hostname, Message: msg})
		}
	}
	status.CompressionQueueLength = len(fw.compressionQueue)

	fw.statusMutex.Lock()
	defer fw.statusMutex.Unlock()
	if !fw.lastFlushAt.IsZero() {
		at := fw.lastFlushAt
		status.LastFlushAt = &at
	}
	if fw.lastCompressionFailure != nil {
		failure := *fw.lastCompressionFailure
		status.LastCompressionFailure = &failure
	}
	if !fw.lastCompressionSuccessAt.IsZero() {
		at := fw.lastCompressionSuccessAt
		status.LastCompressionSuccessAt = &at
	}
	return status
}

// Status returns the state of the logger limit.
func (fw *FileWriter) Status() LoggerStatus {
	fw.loggersMutex.RLock()
	defer fw.loggersMutex.RUnlock()

	status := LoggerStatus{
		Active:           len(fw.loggers),
		Max:              fw.config.SyslogMaxLoggers,
		OverflowMessages: fw.overflowMessagesTotal,
		Released:         fw.releasedTotal,
	}
	if !fw.lastOverflowAt.IsZero() {
		at := fw.lastOverflowAt
		status.LastOverflowAt = &at
	}
	return status
}

// allLoggers returns all loggers including the overflow logger.
func (fw *FileWriter) allLoggers() []*HostLogger {
	fw.loggersMutex.RLock()
	defer fw.loggersMutex.RUnlock()

	all := make([]*HostLogger, 0, len(fw.loggers)+1)
	for _, hl := range fw.loggers {
		all = append(all, hl)
	}
	if fw.overflowLogger != nil {
		all = append(all, fw.overflowLogger)
	}
	return all
}

// releaseIdleLoggers closes and forgets loggers that were idle for longer than
// SYSLOG_LOGGER_IDLE_TIMEOUT and have nothing buffered. Their file stays and
// is reopened with the next message. Must run right after a flush. The
// overflow logger is never released.
func (fw *FileWriter) releaseIdleLoggers(now time.Time) int {
	idleTimeout := time.Duration(fw.config.SyslogLoggerIdleTO) * time.Millisecond
	if idleTimeout <= 0 {
		return 0
	}

	fw.loggersMutex.Lock()
	released := 0
	for key, hl := range fw.loggers {
		if hl.releaseIfIdle(now, idleTimeout) {
			delete(fw.loggers, key)
			released++
		}
	}
	fw.releasedTotal += uint64(released)
	metrics.LoggersReleased.Add(float64(released))
	active := len(fw.loggers)
	fw.loggersMutex.Unlock()

	if released > 0 {
		fw.logger.Info(fmt.Sprintf("Released %d idle loggers", released),
			logging.Any("count", released), logging.Any("active", active))
	}
	return released
}

// Stop flushes remaining messages and closes all files.
func (fw *FileWriter) Stop() error {
	fw.isStopped = true

	if fw.rotationTicker != nil {
		fw.rotationTicker.Stop()
	}

	// Flush and close all loggers
	fw.loggersMutex.Lock()
	defer fw.loggersMutex.Unlock()

	all := make([]*HostLogger, 0, len(fw.loggers)+1)
	for _, hl := range fw.loggers {
		all = append(all, hl)
	}
	if fw.overflowLogger != nil {
		all = append(all, fw.overflowLogger)
	}
	for _, hl := range all {
		if err := hl.Close(); err != nil {
			fw.logger.Error("error closing host logger", logging.Any("hostname", hl.hostname), logging.Any("error", err))
		}
	}

	// Close compression queue and wait for the running compression, like
	// Node.js; a rotated file whose compression did not finish stays on disk
	close(fw.compressionQueue)
	if fw.rotationTicker == nil {
		// Never started: there is no compression worker
		close(fw.compressionDone)
	}
	select {
	case <-fw.compressionDone:
	case <-time.After(compressionShutdownTimeout):
		fw.logger.Warn("Compression still running at shutdown, leaving it unfinished")
	}

	fw.logger.Info("file writer stopped")
	return nil
}

// DeleteHostFiles deletes all log files for a host (current and rotated/compressed).
// It closes the HostLogger if it exists, ensuring the buffer is flushed.
// Returns count of deleted files.
func (fw *FileWriter) DeleteHostFiles(hostname string) (int, error) {
	key := SanitizeName(hostname)

	fw.loggersMutex.Lock()
	hl := fw.loggers[key]
	if hl != nil {
		if err := hl.Close(); err != nil {
			fw.logger.Warn("error closing logger before delete", logging.Any("hostname", key), logging.Any("error", err))
		}
		delete(fw.loggers, key)
	}
	fw.loggersMutex.Unlock()

	// Delete files matching <key>.log, <key>.<date>.log, <key>.<date>.<n>.log,
	// and their .zip archives. Prevent path traversal.
	if strings.Contains(key, "..") || strings.Contains(key, "/") || strings.Contains(key, "\\") {
		return 0, fmt.Errorf("invalid hostname: %s", hostname)
	}

	pattern := filepath.Join(fw.logDir, key+"*")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return 0, fmt.Errorf("failed to glob log files: %w", err)
	}

	deleted := 0
	for _, match := range matches {
		// Only delete files that belong to this host
		base := filepath.Base(match)
		if !strings.HasPrefix(base, key) {
			continue
		}
		if !strings.HasSuffix(match, ".log") &&
			!strings.HasSuffix(match, ".zip") &&
			!strings.HasSuffix(match, ".tmp") {
			continue
		}

		if err := os.Remove(match); err != nil && !errors.Is(err, os.ErrNotExist) {
			fw.logger.Warn("failed to delete file", logging.Any("file", match), logging.Any("error", err))
			continue
		}
		deleted++
	}

	fw.logger.Info("Deleted host files",
		logging.Any("hostname", key),
		logging.Any("deletedCount", deleted))

	return deleted, nil
}

// getOrCreateHostLogger gets or creates the logger for a sanitized hostname,
// or returns the shared overflow logger when SYSLOG_MAX_LOGGERS is reached.
func (fw *FileWriter) getOrCreateHostLogger(key string) *HostLogger {
	fw.loggersMutex.RLock()
	if hl, exists := fw.loggers[key]; exists {
		fw.loggersMutex.RUnlock()
		return hl
	}
	fw.loggersMutex.RUnlock()

	fw.loggersMutex.Lock()
	defer fw.loggersMutex.Unlock()

	// Double-check after acquiring write lock
	if hl, exists := fw.loggers[key]; exists {
		return hl
	}

	if len(fw.loggers) >= fw.config.SyslogMaxLoggers {
		return fw.overflowLoggerLocked(key)
	}

	hl := fw.newHostLogger(key)
	fw.loggers[key] = hl
	fw.logger.Info("Created logger for: " + key)
	return hl
}

// overflowLoggerLocked returns the shared overflow logger and records the
// overflow (must hold loggersMutex for writing).
func (fw *FileWriter) overflowLoggerLocked(key string) *HostLogger {
	if fw.overflowLogger == nil {
		fw.overflowLogger = fw.newHostLogger(OverflowLoggerName)
	}

	fw.overflowMessages++
	fw.overflowMessagesTotal++
	metrics.OverflowMessages.Inc()
	now := time.Now()
	fw.lastOverflowAt = now
	if now.Sub(fw.lastOverflowWarningAt) >= overflowWarningInterval {
		fw.logger.Warn("Logger limit reached, writing messages of new hosts to "+OverflowLoggerName+".log",
			logging.Any("maxLoggers", fw.config.SyslogMaxLoggers),
			logging.Any("hostname", key),
			logging.Any("messagesSinceLastWarning", fw.overflowMessages))
		fw.lastOverflowWarningAt = now
		fw.overflowMessages = 0
	}
	return fw.overflowLogger
}

func (fw *FileWriter) newHostLogger(name string) *HostLogger {
	return NewHostLogger(name, fw.config, fw.logger, func(path string) {
		fw.compressionQueue <- path
	})
}

// rotationLoop periodically checks for file rotations (by time).
func (fw *FileWriter) rotationLoop() {
	for range fw.rotationTicker.C {
		if fw.isStopped {
			return
		}

		for _, hl := range fw.allLoggers() {
			hl.CheckRotation()
		}
	}
}

// compressionShutdownTimeout is how long Stop waits for compressions.
const compressionShutdownTimeout = 60 * time.Second

// compressionWorker processes files for ZIP compression.
func (fw *FileWriter) compressionWorker() {
	defer close(fw.compressionDone)
	for filePath := range fw.compressionQueue {
		start := time.Now()
		err := fw.compressFile(filePath)
		if err != nil {
			metrics.Compressions.WithLabelValues("failure").Inc()
		} else {
			metrics.CompressionDuration.Observe(time.Since(start).Seconds())
			metrics.Compressions.WithLabelValues("success").Inc()
		}
		fw.statusMutex.Lock()
		if err != nil {
			fw.lastCompressionFailure = &CompressionFailure{At: time.Now(), File: filepath.Base(filePath), Message: err.Error()}
		} else {
			fw.lastCompressionSuccessAt = time.Now()
		}
		fw.statusMutex.Unlock()
		if err != nil {
			fw.logger.Error("compression failed", logging.Any("file", filePath), logging.Any("error", err))
		}
	}
}

// compressFile compresses a file into a ZIP archive. The archive is written
// to <file>.zip.tmp and renamed to <file>.zip when it is complete, so
// readers (backups, tests) never see a partial archive. The original is
// deleted only after the archive is complete.
func (fw *FileWriter) compressFile(filePath string) error {
	if _, err := os.Stat(filePath); err != nil {
		return fmt.Errorf("file not found: %w", err)
	}

	zipPath := filePath + ".zip"
	tmpPath := zipPath + ".tmp"
	if err := writeZip(tmpPath, filePath); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, zipPath); err != nil {
		os.Remove(tmpPath)
		return fmt.Errorf("failed to rename ZIP: %w", err)
	}

	// Delete original file after successful compression
	if err := os.Remove(filePath); err != nil {
		fw.logger.Warn("failed to delete original file after compression", logging.Any("file", filePath), logging.Any("error", err))
	}

	fw.logger.Info("file compressed", logging.Any("original", filePath), logging.Any("zip", zipPath))
	return nil
}

// writeZip writes a ZIP archive to zipPath with srcPath as its only entry
// (named like the file) and syncs it to disk.
func writeZip(zipPath, srcPath string) (err error) {
	srcFile, err := os.Open(srcPath)
	if err != nil {
		return fmt.Errorf("failed to open source file: %w", err)
	}
	defer srcFile.Close()

	zipFile, err := os.Create(zipPath)
	if err != nil {
		return fmt.Errorf("failed to create ZIP: %w", err)
	}
	defer func() {
		if closeErr := zipFile.Close(); closeErr != nil && err == nil {
			err = fmt.Errorf("failed to close ZIP: %w", closeErr)
		}
	}()

	zw := zip.NewWriter(zipFile)
	// Best compression (level 9), as in Node.js
	zw.RegisterCompressor(zip.Deflate, func(out io.Writer) (io.WriteCloser, error) {
		return flate.NewWriter(out, flate.BestCompression)
	})
	w, err := zw.Create(filepath.Base(srcPath))
	if err != nil {
		return fmt.Errorf("failed to create ZIP entry: %w", err)
	}
	if _, err := io.Copy(w, srcFile); err != nil {
		return fmt.Errorf("failed to write ZIP entry: %w", err)
	}
	// Close writes the central directory; without it the archive is unreadable
	if err := zw.Close(); err != nil {
		return fmt.Errorf("failed to finish ZIP: %w", err)
	}
	if err := zipFile.Sync(); err != nil {
		return fmt.Errorf("failed to sync ZIP: %w", err)
	}
	return nil
}

// HostLogger implementation

// NewHostLogger creates a new logger for a sanitized hostname (see SanitizeName).
func NewHostLogger(hostname string, cfg *config.Config, logger *logging.Logger, onRotate func(string)) *HostLogger {
	logPath := filepath.Join(cfg.SyslogLogDir, hostname+".log")
	now := getNowWithTestOffset()

	hl := &HostLogger{
		hostname:       hostname,
		logFilePath:    logPath,
		config:         cfg,
		logger:         logger,
		buffer:         make([]string, 0, 1000),
		lastRotateDate: time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()),
		lastRotateTime: now,
		lastActivityAt: time.Now(),
		onRotate:       onRotate,
	}

	// An existing file that was last written on an earlier day (e.g. before
	// a restart past midnight) is rotated under that day with the next message
	if info, err := os.Stat(logPath); err == nil && info.Size() > 0 {
		mtime := info.ModTime().In(now.Location())
		lastWriteDay := time.Date(mtime.Year(), mtime.Month(), mtime.Day(), 0, 0, 0, 0, now.Location())
		if lastWriteDay.Before(hl.lastRotateDate) {
			hl.lastRotateDate = lastWriteDay
		}
	}

	// Open or create the file
	if err := hl.ensureFile(); err != nil {
		logger.Error("failed to open log file", logging.Any("hostname", hostname), logging.Any("error", err))
	}

	return hl
}

// Write adds a message to the buffer.
func (hl *HostLogger) Write(message string) error {
	hl.mutex.Lock()
	defer hl.mutex.Unlock()

	if hl.released {
		return errLoggerReleased
	}
	hl.lastActivityAt = time.Now()

	// Check if rotation is needed before writing
	hl.checkDateRotationLocked()

	// Check size AFTER considering new message
	// Include both flushed data (currentSize) and buffered data (bufferBytes)
	messageSize := int64(len(message) + 1) // +1 for newline
	totalSize := hl.currentSize + int64(hl.bufferBytes) + messageSize
	if hl.config.SyslogFileSizeLimit > 0 && totalSize > int64(hl.config.SyslogFileSizeLimit) {
		if err := hl.flushLocked(); err != nil {
			return err
		}
		hl.rotateFileLocked(getNowWithTestOffset(), "size")
	}

	hl.buffer = append(hl.buffer, message)
	hl.bufferBytes += len(message) + 1 // +1 for newline

	// Auto-flush if buffer is large
	if hl.bufferBytes > 65536 { // 64KB threshold
		return hl.flushLocked()
	}

	return nil
}

// Flush writes buffered lines to disk.
func (hl *HostLogger) Flush() error {
	hl.mutex.Lock()
	defer hl.mutex.Unlock()
	return hl.flushLocked()
}

// flushLocked writes buffered lines (must hold mutex).
func (hl *HostLogger) flushLocked() error {
	if len(hl.buffer) == 0 {
		return nil
	}

	if hl.file == nil {
		if err := hl.ensureFile(); err != nil {
			metrics.WriteErrors.Inc()
			hl.keepUnwrittenLocked(0)
			hl.lastWriteError = &ErrorRecord{At: time.Now(), Message: err.Error()}
			return err
		}
	}

	start := time.Now()
	for i, line := range hl.buffer {
		if _, err := hl.file.WriteString(line + "\n"); err != nil {
			// Keep only the lines not written yet, so a retry does not
			// duplicate the ones before
			metrics.LinesWritten.Add(float64(i))
			hl.keepUnwrittenLocked(i)
			metrics.WriteErrors.Inc()
			hl.lastWriteError = &ErrorRecord{At: time.Now(), Message: err.Error()}
			hl.logger.Error("write failed", logging.Any("hostname", hl.hostname), logging.Any("error", err))
			return err
		}
		hl.currentSize += int64(len(line) + 1)
	}
	written := len(hl.buffer)

	hl.buffer = hl.buffer[:0]
	hl.bufferBytes = 0

	// Sync to disk
	if err := hl.file.Sync(); err != nil {
		metrics.WriteErrors.Inc()
		hl.lastWriteError = &ErrorRecord{At: time.Now(), Message: err.Error()}
		hl.logger.Error("sync failed", logging.Any("hostname", hl.hostname), logging.Any("error", err))
		return err
	}

	metrics.WriteDuration.Observe(time.Since(start).Seconds())
	metrics.LinesWritten.Add(float64(written))
	hl.lastWriteError = nil
	return nil
}

// keepUnwrittenLocked drops the first written lines from the buffer after a
// failed write and limits it to MaxBufferedLines, dropping the oldest lines
// (must hold mutex).
func (hl *HostLogger) keepUnwrittenLocked(written int) {
	hl.buffer = append(hl.buffer[:0], hl.buffer[written:]...)
	if len(hl.buffer) > MaxBufferedLines {
		dropped := len(hl.buffer) - MaxBufferedLines
		hl.buffer = append(hl.buffer[:0], hl.buffer[dropped:]...)
		metrics.LinesDropped.Add(float64(dropped))
		hl.logger.Error(fmt.Sprintf("%s: Write buffer full, dropped %d oldest messages", hl.hostname, dropped))
	}
	hl.bufferBytes = 0
	for _, line := range hl.buffer {
		hl.bufferBytes += len(line) + 1
	}
}

// bufferedLines returns the number of lines not yet written.
func (hl *HostLogger) bufferedLines() int {
	hl.mutex.Lock()
	defer hl.mutex.Unlock()
	return len(hl.buffer)
}

// lastWriteErrorMessage returns the message of the last failed flush, or ""
// if the last flush succeeded.
func (hl *HostLogger) lastWriteErrorMessage() string {
	hl.mutex.Lock()
	defer hl.mutex.Unlock()
	if hl.lastWriteError == nil {
		return ""
	}
	return hl.lastWriteError.Message
}

// CheckRotation checks if file rotation is needed (called from main loop).
func (hl *HostLogger) CheckRotation() {
	hl.mutex.Lock()
	defer hl.mutex.Unlock()
	hl.checkDateRotationLocked()
}

// checkDateRotationLocked checks if rotation is needed by date (must hold mutex).
func (hl *HostLogger) checkDateRotationLocked() {
	now := getNowWithTestOffset()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())

	if today.After(hl.lastRotateDate) {
		hl.rotateFileLocked(today, "daily")
	}
}

// rotateFileLocked rotates the current log file (must hold mutex). reason is
// "daily" or "size" (for metrics). An empty file is not rotated, so no empty
// archives are created.
func (hl *HostLogger) rotateFileLocked(rotateDate time.Time, reason string) {
	// Close current file
	if hl.file != nil {
		hl.file.Close()
		hl.file = nil
	}

	// Rename current file to dated name
	if info, err := os.Stat(hl.logFilePath); err == nil && info.Size() > 0 {
		dateStr := hl.lastRotateDate.Format("2006-01-02")
		// Build rotated path: strip .log, add date, sequence, then .log
		// Example: rothost.log -> rothost.2026-12-01.1.log
		baseName := hl.logFilePath
		if strings.HasSuffix(baseName, ".log") {
			baseName = baseName[:len(baseName)-4]
		}

		rotatedPath := rotatedFilePath(baseName, dateStr)

		if err := os.Rename(hl.logFilePath, rotatedPath); err != nil {
			hl.logger.Error("rotation rename failed", logging.Any("hostname", hl.hostname), logging.Any("error", err))
		} else {
			hl.logger.Info("file rotated", logging.Any("hostname", hl.hostname), logging.Any("old", rotatedPath))
			metrics.Rotations.WithLabelValues(reason).Inc()
			// Queue for compression
			if hl.onRotate != nil {
				hl.onRotate(rotatedPath)
			}
		}
	}

	// Update rotation tracking
	hl.lastRotateDate = time.Date(rotateDate.Year(), rotateDate.Month(), rotateDate.Day(), 0, 0, 0, 0, rotateDate.Location())
	hl.lastRotateTime = rotateDate
	hl.currentSize = 0

	// Create new file
	if err := hl.ensureFile(); err != nil {
		hl.logger.Error("failed to create rotated file", logging.Any("hostname", hl.hostname), logging.Any("error", err))
	}
}

// releaseIfIdle closes the file and marks the logger as released when it was
// idle for longer than idleTimeout and has nothing buffered. Returns true if
// the logger was released.
func (hl *HostLogger) releaseIfIdle(now time.Time, idleTimeout time.Duration) bool {
	hl.mutex.Lock()
	defer hl.mutex.Unlock()

	if hl.released || len(hl.buffer) > 0 || now.Sub(hl.lastActivityAt) <= idleTimeout {
		return false
	}
	if hl.file != nil {
		if err := hl.file.Close(); err != nil {
			hl.logger.Warn("closing idle log file failed", logging.Any("hostname", hl.hostname), logging.Any("error", err))
		}
		hl.file = nil
	}
	hl.released = true
	return true
}

// rotatedFilePath returns a rotated file path for the date that collides
// neither with an earlier rotation of the same day nor with its compressed
// archive (as in Node.js): first base.DATE.log, then base.DATE.1.log, ...
func rotatedFilePath(base, date string) string {
	for index := 0; ; index++ {
		candidate := fmt.Sprintf("%s.%s.log", base, date)
		if index > 0 {
			candidate = fmt.Sprintf("%s.%s.%d.log", base, date, index)
		}
		_, errLog := os.Stat(candidate)
		_, errZip := os.Stat(candidate + ".zip")
		if os.IsNotExist(errLog) && os.IsNotExist(errZip) {
			return candidate
		}
	}
}

// ensureFile ensures the log file exists and is open.
func (hl *HostLogger) ensureFile() error {
	if hl.file != nil {
		return nil
	}

	file, err := os.OpenFile(hl.logFilePath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return fmt.Errorf("failed to open log file: %w", err)
	}

	// Get current file size
	fileInfo, err := file.Stat()
	if err != nil {
		file.Close()
		return err
	}

	hl.file = file
	hl.currentSize = fileInfo.Size()
	return nil
}

// Close flushes and closes the logger.
func (hl *HostLogger) Close() error {
	hl.mutex.Lock()
	defer hl.mutex.Unlock()

	if err := hl.flushLocked(); err != nil {
		hl.logger.Error("flush on close failed", logging.Any("hostname", hl.hostname), logging.Any("error", err))
	}

	if hl.file != nil {
		return hl.file.Close()
	}

	return nil
}
