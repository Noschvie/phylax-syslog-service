// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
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

func TestSettings(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		status     int
		valid      bool
	}{
		{"settings", `{"dbRetentionDays":14,"statsRetentionDays":7}`, 200, true},
		{"unlimited", `{"dbRetentionDays":0,"statsRetentionDays":0}`, 200, true},
		{"database disabled", `{"dbRetentionDays":null,"statsRetentionDays":null}`, 200, true},
		{"old service", "", 404, false},
		{"bad json", `invalid`, 200, false},
		{"null", `null`, 200, false},
		{"negative", `{"statsRetentionDays":-1}`, 200, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/settings" || r.Method != http.MethodGet {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			settings, err := New(server.URL).Settings(context.Background())
			if (err == nil) != tc.valid {
				t.Fatalf("settings %+v, error %v", settings, err)
			}
			if tc.name == "settings" && (settings.DBRetentionDays == nil || *settings.DBRetentionDays != 14 || settings.StatsRetentionDays == nil || *settings.StatsRetentionDays != 7) {
				t.Errorf("settings %+v", settings)
			}
		})
	}
	if _, err := New("").Settings(context.Background()); err == nil {
		t.Error("unconfigured client must fail")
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

func TestDeleteHostMessages(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.EscapedPath()+" "+r.Header.Get("Authorization"))
		if strings.Contains(r.URL.Path, "busy") {
			http.Error(w, "already running", http.StatusConflict)
			return
		}

		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, `{"state":"running","deletedMessages":4,"deletedFiles":2,"deletedHistoryRows":1,"durationMs":9}`)
	}))
	defer srv.Close()
	c := New(srv.URL)

	resp, err := c.DeleteHostMessages(context.Background(), "nas", "tok", false)
	if err != nil || resp != (DeleteHostResponse{State: "running", DeletedMessages: 4, DeletedFiles: 2, DeletedHistoryRows: 1, DurationMs: 9}) {
		t.Fatalf("delete messages: %+v, %v", resp, err)
	}
	if _, err := c.DeleteHostMessages(context.Background(), "a b/c", "tok", true); err != nil {
		t.Fatal(err)
	}
	_, err = c.DeleteHostMessages(context.Background(), "busy", "tok", true)
	var status *StatusError
	if !errors.As(err, &status) || status.Code != http.StatusConflict {
		t.Errorf("conflict: %v", err)
	}
	want := []string{
		"DELETE /api/hosts/nas/messages Bearer tok",
		"DELETE /api/hosts/a%20b%2Fc Bearer tok",
		"DELETE /api/hosts/busy Bearer tok",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("requests:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if _, err := New("").DeleteHostMessages(context.Background(), "nas", "tok", false); err == nil {
		t.Error("unconfigured client did not fail")
	}
}

func TestDeletionRequestsUseShortClientTimeout(t *testing.T) {
	for _, kind := range []string{"delete", "single", "collection"} {
		t.Run(fmt.Sprint(kind), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				<-r.Context().Done()
			}))
			defer srv.Close()
			c := New(srv.URL)
			c.HTTP.Timeout = 20 * time.Millisecond
			var err error
			switch kind {
			case "single":
				_, err = c.HostDeletion(context.Background(), "nas", "tok")
			case "collection":
				_, err = c.HostDeletions(context.Background(), "tok", "running")
			default:
				_, err = c.DeleteHostMessages(context.Background(), "nas", "tok", false)
			}
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("short timeout not applied: %v", err)
			}

		})
	}
}

func TestHostDeletionsRejectsInvalidResponse(t *testing.T) {
	for _, body := range []string{`null`, `[]`, `invalid`} {
		t.Run(body, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			}))
			defer srv.Close()
			if _, err := New(srv.URL).HostDeletions(context.Background(), "tok", ""); err == nil {
				t.Fatal("invalid collection accepted")
			}
		})
	}
}
