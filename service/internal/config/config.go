// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Config holds all service configuration from environment variables
type Config struct {
	// Logging
	LogFormat string // "json" or "text"
	LogLevel  string // "debug", "info", "warn", "error"

	// Syslog Service
	SyslogPort          int
	SyslogUDPBufferSize int
	SyslogLogDir        string
	SyslogFileSizeLimit int
	SyslogFlushInterval int
	SyslogLogFormat     string // "standard" or "extended"
	SyslogMaxLoggers    int
	SyslogLoggerIdleTO  int // milliseconds

	// Database (optional)
	SyslogDBEnabled       bool
	SyslogDBPath          string
	SyslogDBFlushInterval int
	SyslogDBRetentionDays int

	// Health & Metrics
	HealthHost string
	HealthPort int

	// Heartbeat (optional)
	HeartbeatEnabled     bool
	HeartbeatPort        int
	HeartbeatInterval    int
	HeartbeatDestination string

	// Log Retention
	SyslogLogRetentionDays int

	// Timezone
	TZ string
}

// LoadEnvFile loads .env from the current working directory into the
// environment, if it exists. Variables already set in the environment take
// precedence. main calls it before the logger reads LOG_FORMAT and LOG_LEVEL;
// calling it again is harmless.
func LoadEnvFile() {
	readEnvFile(".env")
}

// Load reads configuration from .env file and environment variables
func Load() (*Config, error) {
	// First read .env file if it exists
	readEnvFile(".env")

	cfg := &Config{}

	// Logging
	cfg.LogFormat = getenv("LOG_FORMAT", "json")
	if cfg.LogFormat != "json" && cfg.LogFormat != "text" {
		return nil, fmt.Errorf("invalid LOG_FORMAT: %s (must be 'json' or 'text')", cfg.LogFormat)
	}
	cfg.LogLevel = getenv("LOG_LEVEL", "info")

	// Syslog Service
	var err error
	cfg.SyslogPort, err = getenvInt("SYSLOG_PORT", 514)
	if err != nil {
		return nil, fmt.Errorf("invalid SYSLOG_PORT: %w", err)
	}

	cfg.SyslogUDPBufferSize, err = getenvInt("SYSLOG_UDP_BUFFER_SIZE", 1048576)
	if err != nil {
		return nil, fmt.Errorf("invalid SYSLOG_UDP_BUFFER_SIZE: %w", err)
	}

	cfg.SyslogLogDir = getenv("SYSLOG_LOG_DIR", "./logs")
	if err := os.MkdirAll(cfg.SyslogLogDir, 0755); err != nil {
		return nil, fmt.Errorf("cannot create SYSLOG_LOG_DIR: %w", err)
	}

	cfg.SyslogFileSizeLimit, err = getenvInt("SYSLOG_FILE_SIZE_LIMIT", 52428800)
	if err != nil {
		return nil, fmt.Errorf("invalid SYSLOG_FILE_SIZE_LIMIT: %w", err)
	}

	cfg.SyslogFlushInterval, err = getenvInt("SYSLOG_FLUSH_INTERVAL", 5000)
	if err != nil {
		return nil, fmt.Errorf("invalid SYSLOG_FLUSH_INTERVAL: %w", err)
	}

	cfg.SyslogLogFormat = getenv("SYSLOG_LOG_FORMAT", "standard")

	cfg.SyslogMaxLoggers, err = getenvInt("SYSLOG_MAX_LOGGERS", 1000)
	if err != nil {
		return nil, fmt.Errorf("invalid SYSLOG_MAX_LOGGERS: %w", err)
	}

	cfg.SyslogLoggerIdleTO, err = getenvInt("SYSLOG_LOGGER_IDLE_TIMEOUT", 3600000)
	if err != nil {
		return nil, fmt.Errorf("invalid SYSLOG_LOGGER_IDLE_TIMEOUT: %w", err)
	}

	// Database (optional)
	cfg.SyslogDBEnabled = getenvBool("SYSLOG_DB_ENABLED", false)
	cfg.SyslogDBPath = getenv("SYSLOG_DB_PATH", "/var/lib/phylax/syslog.db")

	cfg.SyslogDBFlushInterval, err = getenvInt("SYSLOG_DB_FLUSH_INTERVAL", 1000)
	if err != nil {
		return nil, fmt.Errorf("invalid SYSLOG_DB_FLUSH_INTERVAL: %w", err)
	}

	cfg.SyslogDBRetentionDays, err = getenvInt("SYSLOG_DB_RETENTION_DAYS", 14)
	if err != nil {
		return nil, fmt.Errorf("invalid SYSLOG_DB_RETENTION_DAYS: %w", err)
	}

	// Health & Metrics
	cfg.HealthHost = getenv("HEALTH_HOST", "127.0.0.1")
	cfg.HealthPort, err = getenvInt("HEALTH_PORT", 8091)
	if err != nil {
		return nil, fmt.Errorf("invalid HEALTH_PORT: %w", err)
	}

	// Heartbeat (optional)
	cfg.HeartbeatEnabled = getenvBool("HEARTBEAT_ENABLED", false)
	cfg.HeartbeatPort, err = getenvInt("HEARTBEAT_PORT", 11514)
	if err != nil {
		return nil, fmt.Errorf("invalid HEARTBEAT_PORT: %w", err)
	}

	cfg.HeartbeatInterval, err = getenvInt("HEARTBEAT_INTERVAL", 5000)
	if err != nil {
		return nil, fmt.Errorf("invalid HEARTBEAT_INTERVAL: %w", err)
	}

	cfg.HeartbeatDestination = getenv("HEARTBEAT_DESTINATION", "127.0.0.1")

	// Log Retention
	cfg.SyslogLogRetentionDays, err = getenvInt("SYSLOG_LOG_RETENTION_DAYS", 30)
	if err != nil {
		return nil, fmt.Errorf("invalid SYSLOG_LOG_RETENTION_DAYS: %w", err)
	}

	// Timezone
	cfg.TZ = getenv("TZ", "UTC")

	return cfg, nil
}

// readEnvFile reads a .env file and sets environment variables
// (simple implementation, only handles KEY=VALUE lines)
func readEnvFile(filename string) {
	file, err := os.Open(filename)
	if err != nil {
		return // .env file is optional
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}

		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			key := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(parts[1])
			// Remove quotes if present
			if (strings.HasPrefix(value, `"`) && strings.HasSuffix(value, `"`)) ||
				(strings.HasPrefix(value, "'") && strings.HasSuffix(value, "'")) {
				value = value[1 : len(value)-1]
			}
			// Only set if not already in environment (an empty value counts as set)
			if _, set := os.LookupEnv(key); !set {
				os.Setenv(key, value)
			}
		}
	}
}

// Helper functions
func getenv(key, defaultValue string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return defaultValue
}

func getenvInt(key string, defaultValue int) (int, error) {
	if value, ok := os.LookupEnv(key); ok {
		intVal, err := strconv.Atoi(value)
		if err != nil {
			return 0, fmt.Errorf("cannot parse %s=%s as integer: %w", key, value, err)
		}
		return intVal, nil
	}
	return defaultValue, nil
}

func getenvBool(key string, defaultValue bool) bool {
	if value, ok := os.LookupEnv(key); ok {
		return value == "true" || value == "1" || value == "yes"
	}
	return defaultValue
}

// MustLoad loads configuration and panics on error
func MustLoad() *Config {
	cfg, err := Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: configuration failed: %v\n", err)
		os.Exit(1)
	}
	return cfg
}
