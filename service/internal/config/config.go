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
	// Retention of message_stats_history, independent of the messages
	SyslogStatsRetentionDays int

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

	// API
	ServiceAPIToken string // shared secret for delete endpoints; empty disables them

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

// Load reads the configuration from the environment (after .env) and
// validates it with the rules of the Node.js implementation. An empty
// variable means its default. The first invalid value is returned as error.
func Load() (*Config, error) {
	readEnvFile(".env")

	v := &validator{}
	cfg := &Config{
		LogFormat: v.oneOf("LOG_FORMAT", "json", "json", "text"),
		LogLevel:  v.str("LOG_LEVEL", "info"),

		SyslogPort:          v.port("SYSLOG_PORT", 514),
		SyslogUDPBufferSize: v.greaterThan("SYSLOG_UDP_BUFFER_SIZE", 1048576, 0),
		SyslogLogDir:        v.str("SYSLOG_LOG_DIR", "./logs"),
		// At least 1 MiB
		SyslogFileSizeLimit: v.greaterThan("SYSLOG_FILE_SIZE_LIMIT", 52428800, 1048576),
		SyslogFlushInterval: v.greaterThan("SYSLOG_FLUSH_INTERVAL", 5000, 0),
		SyslogLogFormat:     v.str("SYSLOG_LOG_FORMAT", "standard"),
		SyslogMaxLoggers:    v.greaterThan("SYSLOG_MAX_LOGGERS", 1000, 0),
		SyslogLoggerIdleTO:  v.nonNegative("SYSLOG_LOGGER_IDLE_TIMEOUT", 3600000),

		SyslogDBEnabled:          v.boolean("SYSLOG_DB_ENABLED", false),
		SyslogDBPath:             v.str("SYSLOG_DB_PATH", "/var/lib/phylax/syslog.db"),
		SyslogDBFlushInterval:    v.greaterThan("SYSLOG_DB_FLUSH_INTERVAL", 1000, 0),
		SyslogDBRetentionDays:    v.nonNegative("SYSLOG_DB_RETENTION_DAYS", 14),
		SyslogStatsRetentionDays: v.nonNegative("SYSLOG_STATS_RETENTION_DAYS", 400),

		HealthHost: v.str("HEALTH_HOST", "127.0.0.1"),
		HealthPort: v.port("HEALTH_PORT", 8091),

		HeartbeatEnabled:     v.boolean("HEARTBEAT_ENABLED", false),
		HeartbeatPort:        v.port("HEARTBEAT_PORT", 11514),
		HeartbeatInterval:    v.greaterThan("HEARTBEAT_INTERVAL", 5000, 0),
		HeartbeatDestination: v.str("HEARTBEAT_DESTINATION", "127.0.0.1"),

		SyslogLogRetentionDays: v.nonNegative("SYSLOG_LOG_RETENTION_DAYS", 30),

		ServiceAPIToken: v.str("SERVICE_API_TOKEN", ""),

		TZ: v.str("TZ", "UTC"),
	}
	if v.err != nil {
		return nil, v.err
	}

	// The log directory must exist (it is created if missing) and be writable
	if err := writableDir(cfg.SyslogLogDir); err != nil {
		return nil, fmt.Errorf("SYSLOG_LOG_DIR directory is not accessible: %s. Error: %w", cfg.SyslogLogDir, err)
	}
	return cfg, nil
}

// validator reads variables and keeps the first error.
type validator struct {
	err error
}

func (v *validator) fail(format string, args ...any) {
	if v.err == nil {
		v.err = fmt.Errorf(format, args...)
	}
}

// str returns the variable, or def when it is unset or empty.
func (v *validator) str(key, def string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return def
}

func (v *validator) oneOf(key, def string, allowed ...string) string {
	value := v.str(key, def)
	for _, a := range allowed {
		if value == a {
			return value
		}
	}
	v.fail("invalid %s: %s (must be one of %s)", key, value, strings.Join(allowed, ", "))
	return def
}

func (v *validator) integer(key string, def int) (int, string, bool) {
	raw := v.str(key, strconv.Itoa(def))
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	return n, raw, err == nil
}

func (v *validator) port(key string, def int) int {
	n, raw, ok := v.integer(key, def)
	if !ok || n < 1 || n > 65535 {
		v.fail("%s must be a valid port (1-65535), got: %s", key, raw)
	}
	return n
}

func (v *validator) greaterThan(key string, def, min int) int {
	n, raw, ok := v.integer(key, def)
	if !ok || n <= min {
		v.fail("%s must be > %d, got: %s", key, min, raw)
	}
	return n
}

func (v *validator) nonNegative(key string, def int) int {
	n, raw, ok := v.integer(key, def)
	if !ok || n < 0 {
		v.fail("%s must be >= 0, got: %s", key, raw)
	}
	return n
}

// boolean accepts only "true" and "false", like the Node.js implementation.
func (v *validator) boolean(key string, def bool) bool {
	switch value := v.str(key, strconv.FormatBool(def)); value {
	case "true":
		return true
	case "false":
		return false
	default:
		v.fail("%s: expected boolean value (true or false), got: %s", key, value)
		return def
	}
}

// writableDir creates dir if needed and checks that it is writable.
func writableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".phylax-write-test-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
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

// MustLoad loads configuration and panics on error
func MustLoad() *Config {
	cfg, err := Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: configuration failed: %v\n", err)
		os.Exit(1)
	}
	return cfg
}
