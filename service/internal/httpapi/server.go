package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/database"
	"github.com/noschvie/phylax-syslog-service/internal/health"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/writer"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/common/expfmt"
)

// HealthFunc returns the current health report.
type HealthFunc func() health.Report

// Server handles HTTP endpoints
type Server struct {
	config     *config.Config
	logger     *logging.Logger
	health     HealthFunc
	gatherer   prometheus.Gatherer
	fileWriter *writer.FileWriter
	dbWriter   *database.Writer
	httpServer *http.Server
}

// NewServer creates a new HTTP API server; getHealth builds the report of
// /health, gatherer provides the metrics of /metrics, fileWriter and dbWriter
// are used for delete operations (can be nil).
func NewServer(cfg *config.Config, logger *logging.Logger, getHealth HealthFunc, gatherer prometheus.Gatherer,
	fileWriter *writer.FileWriter, dbWriter *database.Writer) *Server {
	s := &Server{
		config:     cfg,
		logger:     logger,
		health:     getHealth,
		gatherer:   gatherer,
		fileWriter: fileWriter,
		dbWriter:   dbWriter,
	}

	addr := fmt.Sprintf("%s:%d", s.config.HealthHost, s.config.HealthPort)
	s.httpServer = &http.Server{
		Addr:    addr,
		Handler: s,
	}

	return s
}

// ServeHTTP routes the monitoring requests like the Node.js server:
//
//	GET|HEAD /health   JSON health report; 200 for ok/degraded, 503 for fail
//	GET|HEAD /metrics  Prometheus text format
//	DELETE /api/hosts/{host}/messages  delete messages and log files
//	DELETE /api/hosts/{host}           delete messages, log files and host entry
//
// Other methods get 405, other paths 404.
// Delete routes require SERVICE_API_TOKEN authorization.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Delete routes are disabled (404) unless a token is configured
	if r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/api/hosts/") {
		if s.config.ServiceAPIToken == "" {
			send(w, r, http.StatusNotFound, "text/plain; charset=utf-8", []byte("Not found\n"))
			return
		}
		s.handleDeleteHost(w, r)
		return
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	switch r.URL.Path {
	case "/health":
		s.handleHealth(w, r)
	case "/metrics":
		s.handleMetrics(w, r)
	default:
		send(w, r, http.StatusNotFound, "text/plain; charset=utf-8", []byte("Not found\n"))
	}
}

// send writes a response with Cache-Control: no-store; HEAD gets no body.
func send(w http.ResponseWriter, r *http.Request, status int, contentType string, body []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		w.Write(body)
	}
}

// Handler returns the HTTP handler (for tests).
func (s *Server) Handler() http.Handler {
	return s
}

// ListenAndServe starts the HTTP server
func (s *Server) ListenAndServe() error {
	return s.httpServer.ListenAndServe()
}

// Shutdown gracefully shuts down the HTTP server
func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpServer != nil {
		return s.httpServer.Shutdown(ctx)
	}
	return nil
}

// handleHealth handles GET /health
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	report := s.health()
	body, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		s.logger.Error("Error handling HTTP request", logging.Any("path", r.URL.Path), logging.Any("error", err))
		send(w, r, http.StatusInternalServerError, "text/plain; charset=utf-8", []byte("Internal error\n"))
		return
	}
	send(w, r, report.HTTPStatus(), "application/json; charset=utf-8", append(body, '\n'))
}

// MetricsContentType is the Prometheus text exposition format, as in Node.js.
const MetricsContentType = "text/plain; version=0.0.4; charset=utf-8"

// handleMetrics handles GET /metrics (Prometheus text format)
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	families, err := s.gatherer.Gather()
	if err != nil {
		// Partial results are still useful; client_golang returns what it could gather
		s.logger.Warn("Error gathering metrics", logging.Any("error", err))
	}

	var buf bytes.Buffer
	encoder := expfmt.NewEncoder(&buf, expfmt.NewFormat(expfmt.TypeTextPlain))
	for _, family := range families {
		if err := encoder.Encode(family); err != nil {
			s.logger.Error("Error handling HTTP request", logging.Any("path", r.URL.Path), logging.Any("error", err))
			send(w, r, http.StatusInternalServerError, "text/plain; charset=utf-8", []byte("Internal error\n"))
			return
		}
	}
	send(w, r, http.StatusOK, MetricsContentType, buf.Bytes())
}

// DeleteResponse is the JSON response for successful delete operations
type DeleteResponse struct {
	DeletedMessages    int   `json:"deletedMessages"`
	DeletedFiles       int   `json:"deletedFiles"`
	DeletedHistoryRows int   `json:"deletedHistoryRows"`
	DurationMs         int64 `json:"durationMs"`
}

// handleDeleteHost handles DELETE /api/hosts/{host} and /api/hosts/{host}/messages
func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request) {
	// Check authorization token
	auth := r.Header.Get("Authorization")
	if auth == "" || !strings.HasPrefix(auth, "Bearer ") {
		send(w, r, http.StatusUnauthorized, "text/plain; charset=utf-8", []byte("Unauthorized\n"))
		return
	}

	token := strings.TrimPrefix(auth, "Bearer ")
	if token != s.config.ServiceAPIToken {
		send(w, r, http.StatusForbidden, "text/plain; charset=utf-8", []byte("Forbidden\n"))
		return
	}

	// Extract hostname from path: /api/hosts/{host}/messages or /api/hosts/{host}
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/hosts/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		send(w, r, http.StatusBadRequest, "text/plain; charset=utf-8", []byte("Bad request\n"))
		return
	}

	hostname := parts[0]
	deleteHostEntry := len(parts) == 1

	start := time.Now()

	// Delete messages from database
	var deletedMessages, deletedHistoryRows int
	if s.dbWriter != nil {
		var err error
		deletedMessages, deletedHistoryRows, err = s.dbWriter.DeleteHostMessages(r.Context(), hostname, deleteHostEntry)
		if err != nil {
			s.logger.Error("Failed to delete messages",
				logging.Any("hostname", hostname),
				logging.Any("error", err))
			send(w, r, http.StatusInternalServerError, "text/plain; charset=utf-8",
				[]byte("Failed to delete messages\n"))
			return
		}
	}

	// Delete log files
	var deletedFiles int
	if s.fileWriter != nil {
		var err error
		deletedFiles, err = s.fileWriter.DeleteHostFiles(hostname)
		if err != nil {
			s.logger.Error("Failed to delete files",
				logging.Any("hostname", hostname),
				logging.Any("error", err))
			send(w, r, http.StatusInternalServerError, "text/plain; charset=utf-8",
				[]byte("Failed to delete files\n"))
			return
		}
	}

	duration := time.Since(start)
	resp := DeleteResponse{
		DeletedMessages:    deletedMessages,
		DeletedFiles:       deletedFiles,
		DeletedHistoryRows: deletedHistoryRows,
		DurationMs:         duration.Milliseconds(),
	}

	body, err := json.MarshalIndent(resp, "", "  ")
	if err != nil {
		s.logger.Error("Error marshaling response", logging.Any("error", err))
		send(w, r, http.StatusInternalServerError, "text/plain; charset=utf-8",
			[]byte("Internal error\n"))
		return
	}

	send(w, r, http.StatusOK, "application/json; charset=utf-8", append(body, '\n'))
}
