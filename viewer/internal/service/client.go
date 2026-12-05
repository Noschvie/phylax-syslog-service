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

// DeleteHostResponse is the response from the service DELETE endpoints.
type DeleteHostResponse struct {
	DeletedMessages    int   `json:"deletedMessages"`
	DeletedFiles       int   `json:"deletedFiles"`
	DeletedHistoryRows int   `json:"deletedHistoryRows"`
	DurationMs         int64 `json:"durationMs"`
}

// StatusError is a non-200 answer of the service's delete routes.
type StatusError struct {
	Code int
	Body string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("service answered %d: %s", e.Code, e.Body)
}

// DeleteHostMessages deletes all messages and log files of a host, with
// deleteHostEntry also the host entry and its message count history, through
// the service's DELETE routes with the shared secret token.
func (c *Client) DeleteHostMessages(ctx context.Context, hostname, token string, deleteHostEntry bool) (DeleteHostResponse, error) {
	var resp DeleteHostResponse
	if !c.Configured() {
		return resp, fmt.Errorf("service not configured")
	}

	path := "/api/hosts/" + url.PathEscape(hostname)
	if !deleteHostEntry {
		path += "/messages"
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.BaseURL+path, nil)
	if err != nil {
		return resp, err
	}
	req.Header.Set("Authorization", "Bearer "+token)

	// A deletion can take longer than the health check's client timeout.
	client := *c.HTTP
	client.Timeout = 0
	httpResp, err := client.Do(req)
	if err != nil {
		return resp, err
	}
	defer httpResp.Body.Close()

	if httpResp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(httpResp.Body, 1024))
		return resp, &StatusError{Code: httpResp.StatusCode, Body: strings.TrimSpace(string(body))}
	}
	if err := json.NewDecoder(io.LimitReader(httpResp.Body, 1<<20)).Decode(&resp); err != nil {
		return resp, fmt.Errorf("invalid response: %w", err)
	}
	return resp, nil
}
