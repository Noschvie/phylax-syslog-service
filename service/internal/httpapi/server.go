package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/health"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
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
	httpServer *http.Server
}

// NewServer creates a new HTTP API server; getHealth builds the report of
// /health, gatherer provides the metrics of /metrics.
func NewServer(cfg *config.Config, logger *logging.Logger, getHealth HealthFunc, gatherer prometheus.Gatherer) *Server {
	s := &Server{
		config:   cfg,
		logger:   logger,
		health:   getHealth,
		gatherer: gatherer,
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
