package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/health"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
)

// HealthFunc returns the current health report.
type HealthFunc func() health.Report

// Server handles HTTP endpoints
type Server struct {
	config     *config.Config
	logger     *logging.Logger
	version    string
	startTime  time.Time
	health     HealthFunc
	httpServer *http.Server
}

// NewServer creates a new HTTP API server; version is reported in /metrics,
// getHealth builds the report of /health.
func NewServer(cfg *config.Config, logger *logging.Logger, version string, getHealth HealthFunc) *Server {
	s := &Server{
		config:    cfg,
		logger:    logger,
		version:   version,
		startTime: time.Now(),
		health:    getHealth,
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
//
// Other methods get 405, other paths 404.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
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

// handleMetrics handles GET /metrics (Prometheus text format)
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	uptime := int64(time.Since(s.startTime).Seconds())
	startUnix := s.startTime.Unix()

	// TODO: Implement actual metrics collection
	metrics := fmt.Sprintf(`# HELP phylax_syslog_build_info Phylax Syslog Service build information
# TYPE phylax_syslog_build_info gauge
phylax_syslog_build_info{version="%s",go="1.23"} 1

# HELP phylax_syslog_uptime_seconds Service uptime in seconds
# TYPE phylax_syslog_uptime_seconds gauge
phylax_syslog_uptime_seconds %d

# HELP process_start_time_seconds Unix timestamp when the process started
# TYPE process_start_time_seconds gauge
process_start_time_seconds %d

# HELP process_resident_memory_bytes Resident memory size in bytes
# TYPE process_resident_memory_bytes gauge
process_resident_memory_bytes 0

# HELP go_memstats_heap_inuse_bytes Memory used by heap objects
# TYPE go_memstats_heap_inuse_bytes gauge
go_memstats_heap_inuse_bytes 0

# HELP go_goroutines Number of goroutines
# TYPE go_goroutines gauge
go_goroutines 0
`, s.version, uptime, startUnix)

	send(w, r, http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", []byte(metrics))
}
