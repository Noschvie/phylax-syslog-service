// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/noschvie/phylax-syslog-service/internal/config"
)

// Logger wraps slog.Logger
type Logger struct {
	*slog.Logger
}

// Any is a helper to create an attribute for structured logging
func Any(key string, value interface{}) slog.Attr {
	return slog.Any(key, value)
}

// NewLogger creates a new logger based on LOG_FORMAT and LOG_LEVEL
func NewLogger() (*Logger, error) {
	// Get format from environment (should be set before calling config.Load)
	logFormat := os.Getenv("LOG_FORMAT")
	if logFormat == "" {
		logFormat = "json"
	}

	// Get level from environment
	logLevel := os.Getenv("LOG_LEVEL")
	if logLevel == "" {
		logLevel = "info"
	}

	// Parse log level
	var level slog.Level
	// trace and fatal were valid in the Node.js implementation (pino) and
	// map to the nearest slog level, so existing .env files keep working
	switch strings.ToLower(logLevel) {
	case "trace", "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn":
		level = slog.LevelWarn
	case "error", "fatal":
		level = slog.LevelError
	default:
		return nil, fmt.Errorf("invalid LOG_LEVEL: %s", logLevel)
	}

	var handler slog.Handler

	// Create appropriate handler based on format
	opts := &slog.HandlerOptions{
		Level: level,
		// ReplaceAttr is used to format levels as text instead of numeric
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.LevelKey {
				level := a.Value.Any().(slog.Level)
				a.Value = slog.StringValue(level.String())
			}
			return a
		},
	}

	switch logFormat {
	case "json":
		handler = slog.NewJSONHandler(os.Stdout, opts)
	case "text":
		handler = slog.NewTextHandler(os.Stdout, opts)
	default:
		return nil, fmt.Errorf("invalid LOG_FORMAT: %s (must be 'json' or 'text')", logFormat)
	}

	logger := slog.New(handler)
	return &Logger{logger}, nil
}

// NewLoggerFromConfig creates a logger from loaded configuration
func NewLoggerFromConfig(cfg *config.Config) *Logger {
	var handler slog.Handler

	// Parse log level
	var level slog.Level
	switch strings.ToLower(cfg.LogLevel) {
	case "debug":
		level = slog.LevelDebug
	case "info":
		level = slog.LevelInfo
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	default:
		level = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(groups []string, a slog.Attr) slog.Attr {
			if a.Key == slog.LevelKey {
				level := a.Value.Any().(slog.Level)
				a.Value = slog.StringValue(level.String())
			}
			return a
		},
	}

	switch cfg.LogFormat {
	case "text":
		handler = slog.NewTextHandler(os.Stdout, opts)
	default: // json
		handler = slog.NewJSONHandler(os.Stdout, opts)
	}

	logger := slog.New(handler)
	return &Logger{logger}
}

// With returns a new logger with the given attributes added
func (l *Logger) With(args ...any) *Logger {
	return &Logger{l.Logger.With(args...)}
}

// WithGroup returns a new logger with the given group
func (l *Logger) WithGroup(name string) *Logger {
	return &Logger{l.Logger.WithGroup(name)}
}

// Close closes the logger (for cleanup if needed)
func (l *Logger) Close() error {
	return nil
}

// SetOutput changes the output destination (useful for testing)
func SetOutput(w io.Writer) {
	// This would need to be refactored if we want to support changing output
	// For now, loggers write to os.Stdout which is set at initialization
}
