// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"strings"
	"testing"
	"time"
	_ "time/tzdata"
)

func env(values map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		value, ok := values[name]
		return value, ok
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != ":8090" || cfg.DBPath != "/var/lib/phylax/syslog.db" || cfg.ServiceURL != "" {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if cfg.Location.String() != "UTC" {
		t.Errorf("default location = %s, want UTC", cfg.Location)
	}
	if cfg.LivePollInterval != time.Second || cfg.HostQuietAfter != 24*time.Hour {
		t.Errorf("durations = %s, %s", cfg.LivePollInterval, cfg.HostQuietAfter)
	}
}

func TestLoadValues(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"HTTP_ADDR":          "127.0.0.1:9000",
		"DB_PATH":            "/data/syslog.db",
		"SYSLOG_SERVICE_URL": "http://phylax-syslog:8091/",
		"TZ":                 "Europe/Vienna",
		"LIVE_POLL_INTERVAL": "500ms",
		"HOST_QUIET_AFTER":   "2h",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9000" || cfg.DBPath != "/data/syslog.db" {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if cfg.ServiceURL != "http://phylax-syslog:8091" {
		t.Errorf("ServiceURL = %q, trailing slash must be removed", cfg.ServiceURL)
	}
	if cfg.Location.String() != "Europe/Vienna" {
		t.Errorf("Location = %s", cfg.Location)
	}
	if cfg.LivePollInterval != 500*time.Millisecond || cfg.HostQuietAfter != 2*time.Hour {
		t.Errorf("durations = %s, %s", cfg.LivePollInterval, cfg.HostQuietAfter)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	for name, values := range map[string]map[string]string{
		"unknown time zone": {"TZ": "Europe/Nowhere"},
		"service url":       {"SYSLOG_SERVICE_URL": "phylax-syslog:8091"},
		"service scheme":    {"SYSLOG_SERVICE_URL": "ftp://phylax-syslog"},
		"poll interval":     {"LIVE_POLL_INTERVAL": "1"},
		"poll too fast":     {"LIVE_POLL_INTERVAL": "1ms"},
		"quiet after":       {"HOST_QUIET_AFTER": "tomorrow"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Load(env(values)); err == nil {
				t.Errorf("Load(%v) succeeded, want error", values)
			}
		})
	}
	_, err := Load(env(map[string]string{"TZ": "Europe/Nowhere"}))
	if err == nil || !strings.Contains(err.Error(), "Europe/Nowhere") {
		t.Errorf("error should name the time zone: %v", err)
	}
}

func TestLoadOIDC(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OIDC.Enabled() || !cfg.OIDC.CookieSecure || cfg.OIDC.ClientID != "phylax-syslog-viewer" || cfg.OIDC.RequiredRole != "syslog-viewer" {
		t.Errorf("defaults = %+v", cfg.OIDC)
	}

	cfg, err = Load(env(map[string]string{
		"OIDC_ISSUER_URL":    "https://keycloak.example.org/realms/Tasmofleet/",
		"OIDC_INTERNAL_URL":  "http://keycloak:8080/realms/Tasmofleet",
		"OIDC_CLIENT_SECRET": "secret",
		"OIDC_CALLBACK_URL":  "https://syslog.example.org/auth/callback",
		"OIDC_COOKIE_SECURE": "false",
		"OIDC_REQUIRED_ROLE": "reader",
	}))
	if err != nil {
		t.Fatal(err)
	}
	o := cfg.OIDC
	if !o.Enabled() || o.IssuerURL != "https://keycloak.example.org/realms/Tasmofleet" || o.CookieSecure || o.RequiredRole != "reader" {
		t.Errorf("config = %+v", o)
	}

	for name, values := range map[string]map[string]string{
		"secret missing": {"OIDC_ISSUER_URL": "https://kc/realms/x"},
		"secret only":    {"OIDC_CLIENT_SECRET": "s"},
		"issuer scheme":  {"OIDC_ISSUER_URL": "kc/realms/x", "OIDC_CLIENT_SECRET": "s"},
		"callback path":  {"OIDC_ISSUER_URL": "https://kc/realms/x", "OIDC_CLIENT_SECRET": "s", "OIDC_CALLBACK_URL": "https://v/callback"},
		"cookie secure":  {"OIDC_COOKIE_SECURE": "maybe"},
		"internal url":   {"OIDC_ISSUER_URL": "https://kc/realms/x", "OIDC_CLIENT_SECRET": "s", "OIDC_INTERNAL_URL": "keycloak:8080"},
	} {
		if _, err := Load(env(values)); err == nil {
			t.Errorf("%s: Load(%v) succeeded", name, values)
		}
	}
}
