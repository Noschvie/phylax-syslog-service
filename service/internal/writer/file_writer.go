package writer

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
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

// FileWriter handles writing syslog messages to files with rotation and compression.
type FileWriter struct {
	config           *config.Config
	logger           *logging.Logger
	logDir           string
	loggers          map[string]*HostLogger // hostname -> logger
	loggersMutex     sync.RWMutex
	isStopped        bool
	rotationTicker   *time.Ticker
	compressionQueue chan string // file paths to compress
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

	hl := fw.getOrCreateHostLogger(hostname)
	return hl.Write(formattedLine)
}

// Flush writes all buffered messages to disk.
func (fw *FileWriter) Flush() error {
	fw.loggersMutex.RLock()
	defer fw.loggersMutex.RUnlock()

	var lastErr error
	for _, hl := range fw.loggers {
		if err := hl.Flush(); err != nil {
			lastErr = err
		}
	}
	return lastErr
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

	for _, hl := range fw.loggers {
		if err := hl.Close(); err != nil {
			fw.logger.Error("error closing host logger", logging.Any("hostname", hl.hostname), logging.Any("error", err))
		}
	}

	// Close compression queue
	close(fw.compressionQueue)

	fw.logger.Info("file writer stopped")
	return nil
}

// getOrCreateHostLogger gets or creates a logger for a hostname.
func (fw *FileWriter) getOrCreateHostLogger(hostname string) *HostLogger {
	fw.loggersMutex.RLock()
	if hl, exists := fw.loggers[hostname]; exists {
		fw.loggersMutex.RUnlock()
		return hl
	}
	fw.loggersMutex.RUnlock()

	fw.loggersMutex.Lock()
	defer fw.loggersMutex.Unlock()

	// Double-check after acquiring write lock
	if hl, exists := fw.loggers[hostname]; exists {
		return hl
	}

	hl := NewHostLogger(hostname, fw.config, fw.logger, func(path string) {
		fw.compressionQueue <- path
	})

	fw.loggers[hostname] = hl
	return hl
}

// rotationLoop periodically checks for file rotations (by time).
func (fw *FileWriter) rotationLoop() {
	for range fw.rotationTicker.C {
		if fw.isStopped {
			return
		}

		fw.loggersMutex.RLock()
		for _, hl := range fw.loggers {
			hl.CheckRotation()
		}
		fw.loggersMutex.RUnlock()
	}
}

// compressionWorker processes files for ZIP compression.
func (fw *FileWriter) compressionWorker() {
	for filePath := range fw.compressionQueue {
		if err := fw.compressFile(filePath); err != nil {
			fw.logger.Error("compression failed", logging.Any("file", filePath), logging.Any("error", err))
		}
	}
}

// compressFile compresses a file into a ZIP archive.
func (fw *FileWriter) compressFile(filePath string) error {
	if _, err := os.Stat(filePath); err != nil {
		return fmt.Errorf("file not found: %w", err)
	}

	zipPath := filePath + ".zip"

	// Create ZIP file
	zipFile, err := os.Create(zipPath)
	if err != nil {
		return fmt.Errorf("failed to create ZIP: %w", err)
	}
	defer zipFile.Close()

	zw := zip.NewWriter(zipFile)
	defer zw.Close()

	// Open source file
	srcFile, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("failed to open source file: %w", err)
	}
	defer srcFile.Close()

	// Add to ZIP
	basename := filepath.Base(filePath)
	w, err := zw.Create(basename)
	if err != nil {
		return fmt.Errorf("failed to create ZIP entry: %w", err)
	}

	if _, err = io.Copy(w, srcFile); err != nil {
		return fmt.Errorf("failed to write ZIP entry: %w", err)
	}

	zw.Close()

	// Delete original file after successful compression
	if err := os.Remove(filePath); err != nil {
		fw.logger.Warn("failed to delete original file after compression", logging.Any("file", filePath), logging.Any("error", err))
	}

	fw.logger.Info("file compressed", logging.Any("original", filePath), logging.Any("zip", zipPath))
	return nil
}

// HostLogger implementation

// NewHostLogger creates a new logger for a hostname.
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
		onRotate:       onRotate,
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
		hl.rotateFileLocked(getNowWithTestOffset())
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
			return err
		}
	}

	for _, line := range hl.buffer {
		if _, err := hl.file.WriteString(line + "\n"); err != nil {
			hl.logger.Error("write failed", logging.Any("hostname", hl.hostname), logging.Any("error", err))
			return err
		}
		hl.currentSize += int64(len(line) + 1)
	}

	hl.buffer = hl.buffer[:0]
	hl.bufferBytes = 0

	// Sync to disk
	if err := hl.file.Sync(); err != nil {
		hl.logger.Error("sync failed", logging.Any("hostname", hl.hostname), logging.Any("error", err))
		return err
	}

	return nil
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
		hl.rotateFileLocked(today)
	}
}

// rotateFileLocked rotates the current log file (must hold mutex).
func (hl *HostLogger) rotateFileLocked(rotateDate time.Time) {
	// Close current file
	if hl.file != nil {
		hl.file.Close()
		hl.file = nil
	}

	// Rename current file to dated name
	if _, err := os.Stat(hl.logFilePath); err == nil {
		dateStr := hl.lastRotateDate.Format("2006-01-02")
		// Build rotated path: strip .log, add date, sequence, then .log
		// Example: rothost.log -> rothost.2026-12-01.1.log
		baseName := hl.logFilePath
		if strings.HasSuffix(baseName, ".log") {
			baseName = baseName[:len(baseName)-4]
		}

		// Handle collisions by appending sequence number
		seq := 1
		rotatedPath := fmt.Sprintf("%s.%s.%d.log", baseName, dateStr, seq)
		for {
			if _, err := os.Stat(rotatedPath); err != nil {
				break
			}
			seq++
			rotatedPath = fmt.Sprintf("%s.%s.%d.log", baseName, dateStr, seq)
		}

		if err := os.Rename(hl.logFilePath, rotatedPath); err != nil {
			hl.logger.Error("rotation rename failed", logging.Any("hostname", hl.hostname), logging.Any("error", err))
		} else {
			hl.logger.Info("file rotated", logging.Any("hostname", hl.hostname), logging.Any("old", rotatedPath))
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
