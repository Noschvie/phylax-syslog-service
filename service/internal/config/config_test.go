// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// load runs Load in an empty working directory (no .env) with only the given
// variables set (plus a writable SYSLOG_LOG_DIR).
func load(t *testing.T, env map[string]string) (*Config, error) {
	t.Helper()
	for _, key := range []string{
		"LOG_FORMAT", "LOG_LEVEL", "SYSLOG_PORT", "SYSLOG_UDP_BUFFER_SIZE", "SYSLOG_LOG_DIR",
		"SYSLOG_FILE_SIZE_LIMIT", "SYSLOG_FLUSH_INTERVAL", "SYSLOG_LOG_FORMAT", "SYSLOG_MAX_LOGGERS",
		"SYSLOG_LOGGER_IDLE_TIMEOUT", "SYSLOG_DB_ENABLED", "SYSLOG_DB_PATH", "SYSLOG_DB_FLUSH_INTERVAL",
		"SYSLOG_DB_RETENTION_DAYS", "SYSLOG_STATS_RETENTION_DAYS", "HEALTH_HOST", "HEALTH_PORT", "HEARTBEAT_ENABLED", "HEARTBEAT_PORT",
		"HEARTBEAT_INTERVAL", "HEARTBEAT_DESTINATION", "SYSLOG_LOG_RETENTION_DAYS",
	} {
		t.Setenv(key, "")
		os.Unsetenv(key)
	}
	t.Chdir(t.TempDir())
	if _, ok := env["SYSLOG_LOG_DIR"]; !ok {
		t.Setenv("SYSLOG_LOG_DIR", filepath.Join(t.TempDir(), "logs"))
	}
	for key, value := range env {
		t.Setenv(key, value)
	}
	return Load()
}

func TestDefaults(t *testing.T) {
	cfg, err := load(t, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SyslogPort != 514 || cfg.HealthPort != 8091 || cfg.SyslogFileSizeLimit != 52428800 ||
		cfg.SyslogFlushInterval != 5000 || cfg.SyslogMaxLoggers != 1000 || cfg.SyslogLoggerIdleTO != 3600000 ||
		cfg.SyslogDBEnabled || cfg.HeartbeatEnabled || cfg.SyslogLogRetentionDays != 30 ||
		cfg.SyslogDBRetentionDays != 14 || cfg.SyslogStatsRetentionDays != 400 || cfg.LogFormat != "json" || cfg.SyslogLogFormat != "standard" {
		t.Fatalf("unexpected defaults %+v", cfg)
	}
}

func TestEmptyValueMeansDefault(t *testing.T) {
	cfg, err := load(t, map[string]string{"SYSLOG_PORT": "", "HEARTBEAT_DESTINATION": "", "SYSLOG_DB_ENABLED": ""})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SyslogPort != 514 || cfg.HeartbeatDestination != "127.0.0.1" || cfg.SyslogDBEnabled {
		t.Fatalf("empty values must use the defaults: %+v", cfg)
	}
}

func TestInvalidValuesStopTheStart(t *testing.T) {
	cases := map[string]string{
		"SYSLOG_PORT=0":                    "SYSLOG_PORT must be a valid port (1-65535), got: 0",
		"SYSLOG_PORT=65536":                "SYSLOG_PORT must be a valid port",
		"HEALTH_PORT=abc":                  "HEALTH_PORT must be a valid port",
		"HEARTBEAT_PORT=-1":                "HEARTBEAT_PORT must be a valid port",
		"SYSLOG_FLUSH_INTERVAL=0":          "SYSLOG_FLUSH_INTERVAL must be > 0",
		"SYSLOG_FILE_SIZE_LIMIT=1048576":   "SYSLOG_FILE_SIZE_LIMIT must be > 1048576",
		"SYSLOG_MAX_LOGGERS=0":             "SYSLOG_MAX_LOGGERS must be > 0",
		"SYSLOG_LOGGER_IDLE_TIMEOUT=-5":    "SYSLOG_LOGGER_IDLE_TIMEOUT must be >= 0",
		"SYSLOG_LOG_RETENTION_DAYS=x":      "SYSLOG_LOG_RETENTION_DAYS must be >= 0",
		"HEARTBEAT_ENABLED=yes":            "expected boolean value",
		"SYSLOG_DB_ENABLED=1":              "expected boolean value",
		"LOG_FORMAT=pretty":                "invalid LOG_FORMAT",
		"SYSLOG_DB_FLUSH_INTERVAL=0":       "SYSLOG_DB_FLUSH_INTERVAL must be > 0",
		"HEARTBEAT_INTERVAL=0":             "HEARTBEAT_INTERVAL must be > 0",
		"SYSLOG_UDP_BUFFER_SIZE=0":         "SYSLOG_UDP_BUFFER_SIZE must be > 0",
		"SYSLOG_DB_RETENTION_DAYS=-1":      "SYSLOG_DB_RETENTION_DAYS must be >= 0",
		"SYSLOG_STATS_RETENTION_DAYS=-1":   "SYSLOG_STATS_RETENTION_DAYS must be >= 0",
		"SYSLOG_FILE_SIZE_LIMIT=2097152xx": "SYSLOG_FILE_SIZE_LIMIT must be > 1048576",
	}
	for setting, want := range cases {
		t.Run(setting, func(t *testing.T) {
			key, value, _ := strings.Cut(setting, "=")
			_, err := load(t, map[string]string{key: value})
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("got %v, want error containing %q", err, want)
			}
		})
	}
}

func TestZeroIsAllowedWhereItDisables(t *testing.T) {
	cfg, err := load(t, map[string]string{
		"SYSLOG_LOGGER_IDLE_TIMEOUT": "0", "SYSLOG_LOG_RETENTION_DAYS": "0", "SYSLOG_DB_RETENTION_DAYS": "0",
		"SYSLOG_STATS_RETENTION_DAYS": "0",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SyslogLoggerIdleTO != 0 || cfg.SyslogLogRetentionDays != 0 || cfg.SyslogDBRetentionDays != 0 ||
		cfg.SyslogStatsRetentionDays != 0 {
		t.Fatalf("%+v", cfg)
	}
}

func TestLogDirIsCreatedAndMustBeWritable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	if _, err := load(t, map[string]string{"SYSLOG_LOG_DIR": dir}); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatal("log directory not created")
	}

	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, nil, 0o644)
	_, err := load(t, map[string]string{"SYSLOG_LOG_DIR": filepath.Join(file, "sub")})
	if err == nil || !strings.Contains(err.Error(), "SYSLOG_LOG_DIR directory is not accessible") {
		t.Fatalf("got %v", err)
	}
}

func TestDotEnvDoesNotOverrideTheEnvironment(t *testing.T) {
	_, _ = load(t, nil) // clean environment, temporary working directory
	os.WriteFile(".env", []byte("# comment\nSYSLOG_PORT=5514\nHEALTH_PORT='9000'\nSYSLOG_LOG_FORMAT=extended\n"), 0o644)
	t.Setenv("SYSLOG_LOG_FORMAT", "standard")
	os.Unsetenv("SYSLOG_PORT")
	os.Unsetenv("HEALTH_PORT")

	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SyslogPort != 5514 || cfg.HealthPort != 9000 || cfg.SyslogLogFormat != "standard" {
		t.Fatalf("%+v", cfg)
	}
}
