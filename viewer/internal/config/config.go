// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config reads the viewer configuration from the environment.
package config

import (
	"crypto/rand"
	"fmt"
	"net"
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
	// ServiceAPIToken is the shared secret for the service's delete routes
	// (SERVICE_API_TOKEN); with sign-in and ServiceURL it enables deleting
	// hosts on the hosts page. Empty disables it.
	ServiceAPIToken string
	// Location is the time zone for displayed times and time-range filters (TZ).
	Location *time.Location
	// LivePollInterval is how often the live view reads new messages, default 1s.
	LivePollInterval time.Duration
	// HostQuietAfter marks hosts without messages for this long as quiet, default 24h.
	HostQuietAfter time.Duration
	// BasePath is the path prefix under which a reverse proxy publishes the
	// viewer (BASE_PATH), e.g. "/syslog"; empty means the root. It always
	// starts with a slash and never ends with one.
	BasePath string
	// MQTT is the broker with the Tasmota discovery messages that add a
	// device name to the hostname of a message; disabled without broker.
	MQTT MQTTConfig
	// OIDC is the Keycloak sign-in; disabled when no issuer is configured.
	OIDC OIDCConfig
}

// MQTTConfig is the read-only connection to the MQTT broker.
type MQTTConfig struct {
	// Broker is the address with scheme (mqtt or mqtts), host and port, from
	// MQTT_BROKER and MQTT_PORT. Nil disables the device names.
	Broker   *url.URL
	Username string
	Password string
	// ClientID must be unique per broker; default with a random suffix.
	ClientID string
}

// Enabled reports whether a broker is configured.
func (c MQTTConfig) Enabled() bool { return c.Broker != nil }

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
	// BasePath is Config.BasePath; it sets the cookie paths.
	BasePath string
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
		HTTPAddr:        get("HTTP_ADDR", ":8090"),
		DBPath:          get("DB_PATH", "/var/lib/phylax/syslog.db"),
		ServiceURL:      strings.TrimRight(get("SYSLOG_SERVICE_URL", ""), "/"),
		ServiceAPIToken: get("SERVICE_API_TOKEN", ""),
	}

	basePath, err := NormalizeBasePath(get("BASE_PATH", ""))
	if err != nil {
		return Config{}, err
	}
	cfg.BasePath = basePath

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

	oidc, err := loadOIDC(get, cfg.BasePath)
	if err != nil {
		return Config{}, err
	}
	cfg.OIDC = oidc

	mqtt, err := loadMQTT(get)
	if err != nil {
		return Config{}, err
	}
	cfg.MQTT = mqtt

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

// loadMQTT accepts a host name or address in MQTT_BROKER (with MQTT_PORT) or
// a URL, mqtt://host[:port] or mqtts://host[:port].
func loadMQTT(get func(name, fallback string) string) (MQTTConfig, error) {
	broker := get("MQTT_BROKER", "")
	if broker == "" {
		return MQTTConfig{}, nil
	}
	if !strings.Contains(broker, "://") {
		if strings.Count(broker, ":") > 1 && !strings.HasPrefix(broker, "[") {
			broker = "[" + broker + "]" // IPv6 address
		}
		broker = "mqtt://" + broker
	}
	// The value is not repeated in the errors: it could contain a password.
	u, err := url.Parse(broker)
	if err != nil || (u.Scheme != "mqtt" && u.Scheme != "mqtts") || u.Hostname() == "" ||
		strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return MQTTConfig{}, fmt.Errorf("MQTT_BROKER must be a host name or a URL like mqtt://host:1883 or mqtts://host:8883")
	}
	if u.User != nil {
		return MQTTConfig{}, fmt.Errorf("MQTT_BROKER must not contain credentials, use MQTT_USERNAME and MQTT_PASSWORD")
	}
	port := u.Port()
	if port == "" {
		fallback := "1883"
		if u.Scheme == "mqtts" {
			fallback = "8883"
		}
		port = get("MQTT_PORT", fallback)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return MQTTConfig{}, fmt.Errorf("MQTT port must be between 1 and 65535, got %q", port)
	}
	return MQTTConfig{
		Broker:   &url.URL{Scheme: u.Scheme, Host: net.JoinHostPort(u.Hostname(), port)},
		Username: get("MQTT_USERNAME", ""),
		Password: get("MQTT_PASSWORD", ""),
		ClientID: get("MQTT_CLIENT_ID", "phylax-syslog-viewer-"+rand.Text()[:8]),
	}, nil
}

func loadOIDC(get func(name, fallback string) string, basePath string) (OIDCConfig, error) {
	cfg := OIDCConfig{
		BasePath:     basePath,
		IssuerURL:    strings.TrimRight(get("OIDC_ISSUER_URL", ""), "/"),
		InternalURL:  strings.TrimRight(get("OIDC_INTERNAL_URL", ""), "/"),
		ClientID:     get("OIDC_CLIENT_ID", "phylax-syslog-viewer"),
		ClientSecret: get("OIDC_CLIENT_SECRET", ""),
		CallbackURL:  get("OIDC_CALLBACK_URL", "http://localhost:8090"+basePath+"/auth/callback"),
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
	// The callback must reach the viewer below its base path; a mismatch
	// would only show up as a failed sign-in, so the viewer refuses to start.
	callbackPath := basePath + "/auth/callback"
	callback, _ := url.Parse(cfg.CallbackURL)
	if callback.RawQuery != "" || callback.Fragment != "" || !strings.HasSuffix(callback.Path, callbackPath) {
		if basePath == "" {
			return OIDCConfig{}, fmt.Errorf("OIDC_CALLBACK_URL must end with %s, got %q", callbackPath, cfg.CallbackURL)
		}
		return OIDCConfig{}, fmt.Errorf("OIDC_CALLBACK_URL must end with %s (BASE_PATH=%s), got %q",
			callbackPath, basePath, cfg.CallbackURL)
	}
	return cfg, nil
}

// NormalizeBasePath checks BASE_PATH and returns it with a leading slash and
// without a trailing slash; "" and "/" mean the root and return "". Only
// plain path segments are allowed (letters, digits, "-", "_", ".", "~"), so
// the value can be used in URLs, cookie paths and route patterns as is.
func NormalizeBasePath(value string) (string, error) {
	trimmed := strings.Trim(strings.TrimSpace(value), "/")
	if trimmed == "" {
		return "", nil
	}
	for segment := range strings.SplitSeq(trimmed, "/") {
		if segment == "" || segment == "." || segment == ".." || strings.TrimLeft(segment,
			"abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.~") != "" {
			return "", fmt.Errorf("BASE_PATH must be a path like /syslog (letters, digits, - _ . ~ and single slashes), got %q", value)
		}
	}
	return "/" + trimmed, nil
}

// FromEnvironment loads the configuration from the process environment.
func FromEnvironment() (Config, error) {
	return Load(os.LookupEnv)
}
