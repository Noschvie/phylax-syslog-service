// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/database"
	"github.com/noschvie/phylax-syslog-service/internal/health"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/writer"
	"github.com/prometheus/client_golang/prometheus"
)

// MockFileWriter for testing
type MockFileWriter struct {
	deletedFiles int
	deleteError  error
}

func (m *MockFileWriter) DeleteHostFiles(hostname string) (int, error) {
	return m.deletedFiles, m.deleteError
}

// MockDBWriter for testing
type MockDBWriter struct {
	deletedMessages int
	deleteError     error
}

func (m *MockDBWriter) DeleteHostMessages(ctx context.Context, hostname string, deleteHostEntry bool) (int, error) {
	return m.deletedMessages, m.deleteError
}

func TestDeleteHostMessagesWithoutToken(t *testing.T) {
	cfg := &config.Config{ServiceAPIToken: "secret"}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	fileWriter := &MockFileWriter{deletedFiles: 2}
	dbWriter := &MockDBWriter{deletedMessages: 100}
	
	s := NewServer(cfg, log, func() health.Report { return health.Report{Status: health.StatusOK} },
		prometheus.NewRegistry(), (*writer.FileWriter)(nil), (*database.Writer)(nil))
	
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/hosts/testhost/messages", nil)
	s.Handler().ServeHTTP(rec, req)
	
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestDeleteHostMessagesWithValidToken(t *testing.T) {
	cfg := &config.Config{ServiceAPIToken: "secret"}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	
	// Create a minimal server just for routing (we'll test database separately)
	s := NewServer(cfg, log, func() health.Report { return health.Report{Status: health.StatusOK} },
		prometheus.NewRegistry(), nil, nil)
	
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/hosts/testhost/messages", nil)
	req.Header.Set("Authorization", "Bearer secret")
	s.Handler().ServeHTTP(rec, req)
	
	// Without fileWriter/dbWriter, should return 500 (or handle gracefully)
	if rec.Code != http.StatusOK && rec.Code != http.StatusInternalServerError {
		t.Fatalf("unexpected status %d", rec.Code)
	}
}

func TestDeleteHostWithValidToken(t *testing.T) {
	cfg := &config.Config{ServiceAPIToken: "secret"}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	
	s := NewServer(cfg, log, func() health.Report { return health.Report{Status: health.StatusOK} },
		prometheus.NewRegistry(), nil, nil)
	
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/hosts/testhost", nil)
	req.Header.Set("Authorization", "Bearer secret")
	s.Handler().ServeHTTP(rec, req)
	
	if rec.Code != http.StatusOK && rec.Code != http.StatusInternalServerError {
		t.Fatalf("unexpected status %d", rec.Code)
	}
}

func TestDeleteHostResponseStructure(t *testing.T) {
	cfg := &config.Config{ServiceAPIToken: "secret"}
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	
	s := NewServer(cfg, log, func() health.Report { return health.Report{Status: health.StatusOK} },
		prometheus.NewRegistry(), nil, nil)
	
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodDelete, "/api/hosts/testhost", nil)
	req.Header.Set("Authorization", "Bearer secret")
	s.Handler().ServeHTTP(rec, req)
	
	var resp DeleteResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil && rec.Code == http.StatusOK {
		t.Fatalf("failed to unmarshal response: %v", err)
	}
}
