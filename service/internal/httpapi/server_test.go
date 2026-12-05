// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/health"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/prometheus/client_golang/prometheus"
)

func newTestServer(report health.Report) *Server {
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	return NewServer(&config.Config{}, log, func() health.Report { return report }, prometheus.NewRegistry(), nil, nil)
}

func do(s *Server, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestHealthOKAndDegradedAnswer200(t *testing.T) {
	for _, status := range []string{health.StatusOK, health.StatusDegraded} {
		s := newTestServer(health.Report{Status: status, Version: "v", Checks: map[string]health.Check{
			"udp": {Status: status, Message: "m"},
		}})
		rec := do(s, http.MethodGet, "/health")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: HTTP %d", status, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Fatalf("content type %q", ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
			t.Fatalf("cache control %q", cc)
		}

		// Same shape as viewer/internal/service.Health
		var body struct {
			Status        string `json:"status"`
			Version       string `json:"version"`
			UptimeSeconds int64  `json:"uptimeSeconds"`
			Checks        map[string]struct {
				Status  string `json:"status"`
				Message string `json:"message"`
			} `json:"checks"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Status != status || body.Checks["udp"].Message != "m" {
			t.Fatalf("unexpected body %s", rec.Body.String())
		}
	}
}

func TestHealthFailAnswers503(t *testing.T) {
	s := newTestServer(health.Report{Status: health.StatusFail, Checks: map[string]health.Check{}})
	if rec := do(s, http.MethodGet, "/health"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("HTTP %d", rec.Code)
	}
}

func TestHeadHasNoBody(t *testing.T) {
	s := newTestServer(health.Report{Status: health.StatusOK})
	rec := do(s, http.MethodHead, "/health")
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Fatalf("HTTP %d, body %q", rec.Code, rec.Body.String())
	}
}

func TestMethodNotAllowedAndNotFound(t *testing.T) {
	s := newTestServer(health.Report{Status: health.StatusOK})
	rec := do(s, http.MethodPost, "/health")
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD, DELETE" {
		t.Fatalf("POST: HTTP %d, Allow %q", rec.Code, rec.Header().Get("Allow"))
	}
	if rec := do(s, http.MethodGet, "/nope"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown path: HTTP %d", rec.Code)
	}
}

func TestDeleteHostWithoutToken(t *testing.T) {
	cfg := &config.Config{ServiceAPIToken: "secret"}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := NewServer(cfg, log, func() health.Report { return health.Report{Status: health.StatusOK} }, prometheus.NewRegistry(), nil, nil)
	
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/hosts/testhost/messages", nil)
	s.Handler().ServeHTTP(rec, req)
	
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestDeleteHostWithWrongToken(t *testing.T) {
	cfg := &config.Config{ServiceAPIToken: "secret"}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := NewServer(cfg, log, func() health.Report { return health.Report{Status: health.StatusOK} }, prometheus.NewRegistry(), nil, nil)
	
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/hosts/testhost/messages", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	s.Handler().ServeHTTP(rec, req)
	
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}
}

func TestDeleteHostWithoutConfiguredToken(t *testing.T) {
	cfg := &config.Config{ServiceAPIToken: ""}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s := NewServer(cfg, log, func() health.Report { return health.Report{Status: health.StatusOK} }, prometheus.NewRegistry(), nil, nil)
	
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/hosts/testhost/messages", nil)
	req.Header.Set("Authorization", "Bearer anything")
	s.Handler().ServeHTTP(rec, req)
	
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}
