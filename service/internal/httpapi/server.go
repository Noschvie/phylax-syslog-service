package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
)

// HealthResponse represents the health check response
type HealthResponse struct {
	Status    string            `json:"status"`
	Version   string            `json:"version"`
	Uptime    int64             `json:"uptimeSeconds"`
	Checks    map[string]string `json:"checks"`
	Timestamp string            `json:"timestamp"`
}

// Server handles HTTP endpoints
type Server struct {
	config     *config.Config
	logger     *logging.Logger
	version    string
	startTime  time.Time
	mux        *http.ServeMux
	httpServer *http.Server
}

// NewServer creates a new HTTP API server; version is reported in /health
// and /metrics.
func NewServer(cfg *config.Config, logger *logging.Logger, version string) *Server {
	s := &Server{
		config:    cfg,
		logger:    logger,
		version:   version,
		startTime: time.Now(),
		mux:       http.NewServeMux(),
	}

	s.mux.HandleFunc("/health", s.handleHealth)
	s.mux.HandleFunc("/metrics", s.handleMetrics)

	addr := fmt.Sprintf("%s:%d", s.config.HealthHost, s.config.HealthPort)
	s.httpServer = &http.Server{
		Addr:    addr,
		Handler: s.mux,
	}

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
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "application/json")

	resp := HealthResponse{
		Status:    "ok",
		Version:   s.version,
		Uptime:    int64(time.Since(s.startTime).Seconds()),
		Checks:    make(map[string]string),
		Timestamp: time.Now().UTC().Format(time.RFC3339),
	}

	// TODO: Add actual health checks
	resp.Checks["udp"] = "ok"
	resp.Checks["storage"] = "ok"
	resp.Checks["flush"] = "ok"
	resp.Checks["compression"] = "ok"
	resp.Checks["retention"] = "ok"
	resp.Checks["loggers"] = "ok"
	resp.Checks["database"] = "ok"

	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)
}

// handleMetrics handles GET /metrics (Prometheus text format)
func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "text/plain; version=0.0.4")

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

	w.WriteHeader(http.StatusOK)
	w.Write([]byte(metrics))
}
