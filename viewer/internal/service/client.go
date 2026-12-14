// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package service reads the health report of the Phylax Syslog Service
// (GET /health, docs/monitoring.md) and forwards host deletions to it.
package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Check is one check of the health report.
type Check struct {
	Status  string `json:"status"`
	Message string `json:"message"`
}

// Health is the health report of the service.
type Health struct {
	Status        string           `json:"status"` // ok, degraded or fail
	Version       string           `json:"version"`
	UptimeSeconds int64            `json:"uptimeSeconds"`
	Checks        map[string]Check `json:"checks"`
}

// Settings is the service's effective retention configuration. Nil means the
// database is disabled or the setting is unavailable; zero means unlimited.
type Settings struct {
	DBRetentionDays    *int `json:"dbRetentionDays"`
	StatsRetentionDays *int `json:"statsRetentionDays"`
}

// Client queries the service. A zero BaseURL means "not configured".
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// New returns a client with a short timeout; the overview must not hang on the service.
func New(baseURL string) *Client {
	return &Client{BaseURL: baseURL, HTTP: &http.Client{Timeout: 3 * time.Second}}
}

// Configured reports whether a service URL is set.
func (c *Client) Configured() bool { return c != nil && c.BaseURL != "" }

// Health returns the health report. The service answers 503 with a valid
// report when a check fails, so both 200 and 503 are read.
func (c *Client) Health(ctx context.Context) (Health, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/health", nil)
	if err != nil {
		return Health{}, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Health{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusServiceUnavailable {
		return Health{}, fmt.Errorf("unexpected status %s", resp.Status)
	}
	var health Health
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&health); err != nil {
		return Health{}, fmt.Errorf("invalid health report: %w", err)
	}
	return health, nil
}

// Settings reads the optional retention settings from the service.
func (c *Client) Settings(ctx context.Context) (Settings, error) {
	if !c.Configured() {
		return Settings{}, fmt.Errorf("service not configured")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/settings", nil)
	if err != nil {
		return Settings{}, err
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Settings{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Settings{}, fmt.Errorf("unexpected settings status %s", resp.Status)
	}
	var settings *Settings
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&settings); err != nil {
		return Settings{}, fmt.Errorf("invalid settings: %w", err)
	}
	if settings == nil || (settings.DBRetentionDays != nil && *settings.DBRetentionDays < 0) ||
		(settings.StatsRetentionDays != nil && *settings.StatsRetentionDays < 0) {
		return Settings{}, fmt.Errorf("invalid retention settings")
	}
	return *settings, nil
}

// DeleteHostResponse is the response from the service DELETE endpoints.
type DeleteHostResponse struct {
	DeletedMessages    int       `json:"deletedMessages"`
	DeletedFiles       int       `json:"deletedFiles"`
	DeletedHistoryRows int       `json:"deletedHistoryRows"`
	DurationMs         int64     `json:"durationMs"`
	State              string    `json:"state"`
	Variant            string    `json:"variant"`
	StartedAt          time.Time `json:"startedAt"`
	Error              string    `json:"error,omitempty"`
	// HostEntryKept: Remove host kept the host in the list because it sent
	// new messages while it was being deleted.
	HostEntryKept bool `json:"hostEntryKept,omitempty"`
}

// StatusError is a non-200 answer of the service's delete routes.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("service answered %d: %s", e.Code, e.Body)
}

// DeleteHostMessages starts a background deletion of messages and log files, with
// deleteHostEntry also the host entry and its message count history, through
// the service's DELETE routes with the shared secret token.
func (c *Client) DeleteHostMessages(ctx context.Context, hostname, token string, deleteHostEntry bool) (DeleteHostResponse, error) {
	path := "/api/hosts/" + url.PathEscape(hostname)
	if !deleteHostEntry {
		path += "/messages"
	}

	return c.deletionRequest(ctx, http.MethodDelete, path, token, http.StatusAccepted)
}

// HostDeletion returns the most recent deletion of this host (state "none" if absent).
func (c *Client) HostDeletion(ctx context.Context, hostname, token string) (DeleteHostResponse, error) {
	return c.deletionRequest(ctx, http.MethodGet, "/api/hosts/"+url.PathEscape(hostname)+"/deletion", token, http.StatusOK)
}

func (c *Client) deletionRequest(ctx context.Context, method, path, token string, expectedStatus int) (DeleteHostResponse, error) {
	var resp DeleteHostResponse
	err := c.requestDeletion(ctx, method, path, token, expectedStatus, &resp)
	return resp, err
}

// HostDeletions returns the service's retained deletion jobs, optionally filtered by state.
func (c *Client) HostDeletions(ctx context.Context, token, state string) (map[string]DeleteHostResponse, error) {
	path := "/api/deletions"
	if state != "" {
		path += "?state=" + url.QueryEscape(state)
	}
	var jobs map[string]DeleteHostResponse
	if err := c.requestDeletion(ctx, http.MethodGet, path, token, http.StatusOK, &jobs); err != nil {
		return nil, err
	}
	if jobs == nil {
		return nil, fmt.Errorf("invalid response: expected deletion jobs object")
	}
	return jobs, nil
}

func (c *Client) requestDeletion(ctx context.Context, method, path, token string, expectedStatus int, result any) error {
	if !c.Configured() {
		return fmt.Errorf("service not configured")
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	httpResp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != expectedStatus {
		body, _ := io.ReadAll(io.LimitReader(httpResp.Body, 1024))
		return &StatusError{Code: httpResp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	if err := json.NewDecoder(io.LimitReader(httpResp.Body, 1<<20)).Decode(result); err != nil {
		return fmt.Errorf("invalid response: %w", err)
	}
	return nil
}
