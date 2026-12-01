// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config reads the viewer configuration from the environment.
package config

import (
	"fmt"
	"net/url"
	"os"
	"strconv"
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
	// OIDC is the Keycloak sign-in; disabled when no issuer is configured.
	OIDC OIDCConfig
}

// OIDCConfig configures the sign-in with Keycloak. The variable names are
// those of the PMSS API Tester (viewer design, section 6).
type OIDCConfig struct {
	// IssuerURL is the realm URL as the browser sees it, e.g.
	// https://keycloak.example.org/realms/Tasmofleet. Empty disables sign-in.
	IssuerURL string
	// InternalURL optionally reaches the same realm from the container,
	// e.g. http://keycloak:8080/realms/Tasmofleet (OIDC_INTERNAL_URL).
	InternalURL  string
	ClientID     string
	ClientSecret string
	// CallbackURL is the redirect URI registered in Keycloak, ending in /auth/callback.
	CallbackURL string
	// CookieSecure marks the session cookie Secure (HTTPS only), default true.
	CookieSecure bool
	// RequiredRole is the client role of ClientID that grants access.
	RequiredRole string
}

// Enabled reports whether sign-in is configured.
func (c OIDCConfig) Enabled() bool { return c.IssuerURL != "" }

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

	oidc, err := loadOIDC(get)
	if err != nil {
		return Config{}, err
	}
	cfg.OIDC = oidc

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

func loadOIDC(get func(name, fallback string) string) (OIDCConfig, error) {
	cfg := OIDCConfig{
		IssuerURL:    strings.TrimRight(get("OIDC_ISSUER_URL", ""), "/"),
		InternalURL:  strings.TrimRight(get("OIDC_INTERNAL_URL", ""), "/"),
		ClientID:     get("OIDC_CLIENT_ID", "phylax-syslog-viewer"),
		ClientSecret: get("OIDC_CLIENT_SECRET", ""),
		CallbackURL:  get("OIDC_CALLBACK_URL", "http://localhost:8090/auth/callback"),
		RequiredRole: get("OIDC_REQUIRED_ROLE", "syslog-viewer"),
		CookieSecure: true,
	}
	secure := get("OIDC_COOKIE_SECURE", "true")
	parsed, err := strconv.ParseBool(secure)
	if err != nil {
		return OIDCConfig{}, fmt.Errorf("OIDC_COOKIE_SECURE must be true or false, got %q", secure)
	}
	cfg.CookieSecure = parsed

	if !cfg.Enabled() {
		if cfg.ClientSecret != "" {
			return OIDCConfig{}, fmt.Errorf("OIDC_CLIENT_SECRET is set but OIDC_ISSUER_URL is empty")
		}
		return cfg, nil
	}
	if cfg.ClientSecret == "" {
		return OIDCConfig{}, fmt.Errorf("OIDC_CLIENT_SECRET is required with OIDC_ISSUER_URL (confidential client)")
	}
	for name, value := range map[string]string{
		"OIDC_ISSUER_URL":   cfg.IssuerURL,
		"OIDC_INTERNAL_URL": cfg.InternalURL,
		"OIDC_CALLBACK_URL": cfg.CallbackURL,
	} {
		if value == "" {
			continue
		}
		u, err := url.Parse(value)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return OIDCConfig{}, fmt.Errorf("%s must be an http(s) URL, got %q", name, value)
		}
	}
	if !strings.HasSuffix(cfg.CallbackURL, "/auth/callback") {
		return OIDCConfig{}, fmt.Errorf("OIDC_CALLBACK_URL must end with /auth/callback, got %q", cfg.CallbackURL)
	}
	return cfg, nil
}

// FromEnvironment loads the configuration from the process environment.
func FromEnvironment() (Config, error) {
	return Load(os.LookupEnv)
}
