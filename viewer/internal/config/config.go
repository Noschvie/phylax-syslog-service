// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config reads the viewer configuration from the environment.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
)

// Config is the viewer configuration (docs/design/viewer-design-v0.2.md, section 7.2).
type Config struct {
	// HTTPAddr is the listen address, default ":8090".
	HTTPAddr string
	// DBPath is the message database written by the service; opened read-only.
	DBPath string
	// ServiceURL is the base URL of the syslog service for /health; empty disables the status card.
	ServiceURL string
	// Location is the time zone for displayed times and time-range filters (TZ).
	Location *time.Location
	// LivePollInterval is how often the live view reads new messages, default 1s.
	LivePollInterval time.Duration
	// HostQuietAfter marks hosts without messages for this long as quiet, default 24h.
	HostQuietAfter time.Duration
}

// Load reads and validates the configuration. lookup is os.LookupEnv in production.
func Load(lookup func(string) (string, bool)) (Config, error) {
	get := func(name, fallback string) string {
		if value, ok := lookup(name); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
		return fallback
	}

	cfg := Config{
		HTTPAddr:   get("HTTP_ADDR", ":8090"),
		DBPath:     get("DB_PATH", "/var/lib/phylax/syslog.db"),
		ServiceURL: strings.TrimRight(get("SYSLOG_SERVICE_URL", ""), "/"),
	}

	if cfg.ServiceURL != "" {
		parsed, err := url.Parse(cfg.ServiceURL)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return Config{}, fmt.Errorf("SYSLOG_SERVICE_URL must be an http(s) URL, got %q", cfg.ServiceURL)
		}
	}

	durations := []struct {
		name     string
		fallback string
		min, max time.Duration
		target   *time.Duration
	}{
		{"LIVE_POLL_INTERVAL", "1s", 100 * time.Millisecond, time.Minute, &cfg.LivePollInterval},
		{"HOST_QUIET_AFTER", "24h", time.Minute, 365 * 24 * time.Hour, &cfg.HostQuietAfter},
	}
	for _, d := range durations {
		value := get(d.name, d.fallback)
		parsed, err := time.ParseDuration(value)
		if err != nil || parsed < d.min || parsed > d.max {
			return Config{}, fmt.Errorf("%s must be a duration between %s and %s (e.g. %s), got %q",
				d.name, d.min, d.max, d.fallback, value)
		}
		*d.target = parsed
	}

	// The binary embeds the time zone database (time/tzdata), so every IANA
	// name works in the distroless image. An unknown name is an error instead
	// of a silent fallback to UTC.
	tz := get("TZ", "UTC")
	location, err := time.LoadLocation(tz)
	if err != nil {
		return Config{}, fmt.Errorf("TZ %q is not a known time zone: %w", tz, err)
	}
	cfg.Location = location

	return cfg, nil
}

// FromEnvironment loads the configuration from the process environment.
func FromEnvironment() (Config, error) {
	return Load(os.LookupEnv)
}
