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
	if cfg.HTTPAddr != ":8090" || cfg.DBPath != "/var/lib/phylax/syslog.db" || cfg.ServiceURL != "" || cfg.MQTT.Enabled() {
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
		"SERVICE_API_TOKEN":  " s3cret ",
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
	if cfg.ServiceAPIToken != "s3cret" {
		t.Errorf("ServiceAPIToken = %q", cfg.ServiceAPIToken)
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

func TestLoadMQTT(t *testing.T) {
	for _, tt := range []struct{ broker, port, want string }{
		{"broker.example.com", "", "mqtt://broker.example.com:1883"},
		{" 10.0.0.5 ", "1884", "mqtt://10.0.0.5:1884"},
		{"broker:1999", "1884", "mqtt://broker:1999"},
		{"::1", "", "mqtt://[::1]:1883"},
		{"mqtt://broker/", "", "mqtt://broker:1883"},
		{"mqtts://broker", "", "mqtts://broker:8883"},
		{"mqtts://broker:9999", "1883", "mqtts://broker:9999"},
	} {
		cfg, err := Load(env(map[string]string{"MQTT_BROKER": tt.broker, "MQTT_PORT": tt.port}))
		if err != nil {
			t.Errorf("%q: %v", tt.broker, err)
			continue
		}
		if got := cfg.MQTT.Broker.String(); got != tt.want {
			t.Errorf("%q: broker = %s, want %s", tt.broker, got, tt.want)
		}
		if !strings.HasPrefix(cfg.MQTT.ClientID, "phylax-syslog-viewer-") {
			t.Errorf("client ID = %q", cfg.MQTT.ClientID)
		}
	}

	cfg, err := Load(env(map[string]string{
		"MQTT_BROKER": "broker", "MQTT_USERNAME": "viewer", "MQTT_PASSWORD": "secret", "MQTT_CLIENT_ID": "phylax",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if m := cfg.MQTT; m.Username != "viewer" || m.Password != "secret" || m.ClientID != "phylax" {
		t.Errorf("credentials or client ID not read: %+v", m)
	}

	for name, values := range map[string]map[string]string{
		"scheme":      {"MQTT_BROKER": "http://broker"},
		"no host":     {"MQTT_BROKER": "mqtt://"},
		"path":        {"MQTT_BROKER": "mqtt://broker/x"},
		"credentials": {"MQTT_BROKER": "mqtt://user:hunter2@broker"},
		"port":        {"MQTT_BROKER": "broker", "MQTT_PORT": "70000"},
	} {
		_, err := Load(env(values))
		if err == nil {
			t.Errorf("%s: Load(%v) succeeded", name, values)
		} else if strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: error shows the password: %v", name, err)
		}
	}
}

func TestNormalizeBasePath(t *testing.T) {
	for input, want := range map[string]string{
		"":                 "",
		"/":                "",
		"  ":               "",
		"syslog":           "/syslog",
		"/syslog":          "/syslog",
		"/syslog/":         "/syslog",
		" /tools/syslog/ ": "/tools/syslog",
		"/a-b_c.d~e":       "/a-b_c.d~e",
	} {
		got, err := NormalizeBasePath(input)
		if err != nil || got != want {
			t.Errorf("NormalizeBasePath(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	for _, input := range []string{"/a//b", "/../x", "/./x", "/sys log", "/syslog?x", "/syslog#x", "/sys%20log", "/süd", `/a\b`} {
		if got, err := NormalizeBasePath(input); err == nil {
			t.Errorf("NormalizeBasePath(%q) = %q, want error", input, got)
		}
	}
}

func TestLoadBasePath(t *testing.T) {
	cfg, err := Load(env(map[string]string{"BASE_PATH": "/syslog/"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.BasePath != "/syslog" || cfg.OIDC.BasePath != "/syslog" || cfg.OIDC.CallbackURL != "http://localhost:8090/syslog/auth/callback" {
		t.Errorf("base path = %q, OIDC = %+v", cfg.BasePath, cfg.OIDC)
	}
	if _, err := Load(env(map[string]string{"BASE_PATH": "/a/../b"})); err == nil || !strings.Contains(err.Error(), "BASE_PATH") {
		t.Errorf("invalid BASE_PATH: err = %v", err)
	}

	oidc := map[string]string{"OIDC_ISSUER_URL": "https://kc/realms/x", "OIDC_CLIENT_SECRET": "s"}
	with := func(extra map[string]string) map[string]string {
		values := map[string]string{}
		for k, v := range oidc {
			values[k] = v
		}
		for k, v := range extra {
			values[k] = v
		}
		return values
	}
	if _, err := Load(env(with(map[string]string{
		"BASE_PATH": "/syslog", "OIDC_CALLBACK_URL": "https://server.example.com/syslog/auth/callback",
	}))); err != nil {
		t.Errorf("matching callback: %v", err)
	}
	// Start-up check (P-4): the callback must end in BASE_PATH + /auth/callback.
	for name, callback := range map[string]string{
		"without base path": "https://server.example.com/auth/callback",
		"other base path":   "https://server.example.com/logs/auth/callback",
		"with query":        "https://server.example.com/syslog/auth/callback?x=1",
	} {
		_, err := Load(env(with(map[string]string{"BASE_PATH": "/syslog", "OIDC_CALLBACK_URL": callback})))
		if err == nil || !strings.Contains(err.Error(), "/syslog/auth/callback") || !strings.Contains(err.Error(), "BASE_PATH=/syslog") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}
