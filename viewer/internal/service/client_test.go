// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealthReadsOkAndFailReports(t *testing.T) {
	for status, body := range map[int]string{
		http.StatusOK:                 `{"status":"degraded","version":"2026.12.01.3","uptimeSeconds":42,"checks":{"udp":{"status":"ok","message":"Listening"}}}`,
		http.StatusServiceUnavailable: `{"status":"fail","version":"x","uptimeSeconds":1,"checks":{"storage":{"status":"fail","message":"not writable"}}}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/health" {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(status)
			w.Write([]byte(body))
		}))
		health, err := New(server.URL).Health(context.Background())
		server.Close()
		if err != nil {
			t.Fatalf("status %d: %v", status, err)
		}
		if status == http.StatusOK && (health.Status != "degraded" || health.Version != "2026.12.01.3" || health.Checks["udp"].Message != "Listening") {
			t.Errorf("200: %+v", health)
		}
		if status == http.StatusServiceUnavailable && (health.Status != "fail" || health.Checks["storage"].Status != "fail") {
			t.Errorf("503: %+v", health)
		}
	}
}

func TestHealthErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	if _, err := New(server.URL).Health(context.Background()); err == nil {
		t.Error("500 must be an error")
	}

	invalid := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("OK"))
	}))
	defer invalid.Close()
	if _, err := New(invalid.URL).Health(context.Background()); err == nil {
		t.Error("plain OK (old service versions) must be an error")
	}

	if _, err := New("http://127.0.0.1:1").Health(context.Background()); err == nil {
		t.Error("unreachable service must be an error")
	}
	if (&Client{}).Configured() || !New("http://x").Configured() {
		t.Error("Configured")
	}
}
