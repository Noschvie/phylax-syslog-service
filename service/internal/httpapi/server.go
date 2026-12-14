package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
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

type hostMessageDeleter interface {
	DeleteHostMessagesProgress(context.Context, string, bool, func(int, int)) (int, int, bool, error)
}

// Server handles HTTP endpoints
type Server struct {
	config     *config.Config
	logger     *logging.Logger
	health     HealthFunc
	gatherer   prometheus.Gatherer
	fileWriter *writer.FileWriter
	dbWriter   hostMessageDeleter
	httpServer *http.Server
	jobsMu     sync.Mutex
	jobs       map[string]DeletionStatus
	jobsCtx    context.Context
	cancelJobs context.CancelFunc
	jobsWG     sync.WaitGroup
	// progressLogInterval is the least time between two "Host deletion
	// progress" lines of a job.
	progressLogInterval time.Duration
	stopping            bool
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
		jobs:       make(map[string]DeletionStatus),

		progressLogInterval: DeletionProgressLogInterval,
	}
	if dbWriter != nil {
		s.dbWriter = dbWriter
	}
	s.jobsCtx, s.cancelJobs = context.WithCancel(context.Background())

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
//	GET|HEAD /api/settings  effective retention settings
//	DELETE /api/hosts/{host}/messages  delete messages and log files
//	DELETE /api/hosts/{host}           delete messages, log files and host entry
//	GET /api/hosts/{host}/deletion     latest deletion job and progress
//	GET /api/deletions                 deletion jobs, optionally filtered by state
//
// Other methods get 405, other paths 404.
// Delete routes require SERVICE_API_TOKEN authorization.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/api/deletions" && r.Method == http.MethodGet {
		if s.config.ServiceAPIToken == "" {
			send(w, r, http.StatusNotFound, "text/plain; charset=utf-8", []byte("Not found\n"))
			return
		}
		if s.authorizeDeletion(w, r) {
			s.handleDeletions(w, r)
		}
		return
	}
	// Delete routes are disabled (404) unless a token is configured
	if strings.HasPrefix(r.URL.Path, "/api/hosts/") && (r.Method == http.MethodDelete || r.Method == http.MethodGet) {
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
	case "/api/settings":
		s.handleSettings(w, r)
	default:
		send(w, r, http.StatusNotFound, "text/plain; charset=utf-8", []byte("Not found\n"))
	}
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	settings := struct {
		DBRetentionDays    *int `json:"dbRetentionDays"`
		StatsRetentionDays *int `json:"statsRetentionDays"`
		LogRetentionDays   int  `json:"logRetentionDays"`
	}{
		LogRetentionDays: s.config.SyslogLogRetentionDays,
	}
	if s.config.SyslogDBEnabled {
		settings.DBRetentionDays = &s.config.SyslogDBRetentionDays
		settings.StatsRetentionDays = &s.config.SyslogStatsRetentionDays
	}
	body, err := json.Marshal(settings)
	if err != nil {
		s.logger.Error("Error handling HTTP request", logging.Any("path", r.URL.Path), logging.Any("error", err))
		send(w, r, http.StatusInternalServerError, "text/plain; charset=utf-8", []byte("Internal error\n"))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "max-age=300")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		w.Write(append(body, '\n'))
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
	s.jobsMu.Lock()
	s.stopping = true
	s.cancelJobs()
	s.jobsMu.Unlock()
	var shutdownErr error
	if s.httpServer != nil {
		shutdownErr = s.httpServer.Shutdown(ctx)
	}
	done := make(chan struct{})
	go func() {
		s.jobsWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return shutdownErr
	case <-ctx.Done():
		// The caller closes the database and file writers next; a job still
		// running then fails on the closed writer.
		s.logger.Warn("Deletion jobs still running at shutdown", "error", ctx.Err())
		return ctx.Err()
	}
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
	// HostEntryKept: Remove host kept the hosts entry because the host sent
	// new messages during the deletion (its first_seen starts anew).
	HostEntryKept bool `json:"hostEntryKept,omitempty"`
}

// DeletionStatus is the last in-memory job for a host, retained until the next
// deletion of that host or a service restart. State is running, done or
// failed; the status route answers state "none" for a host without a job.
type DeletionStatus struct {
	DeleteResponse
	State     string    `json:"state"`
	Variant   string    `json:"variant,omitempty"`
	StartedAt time.Time `json:"startedAt,omitzero"`
	Error     string    `json:"error,omitempty"`
}

func (s *Server) authorizeDeletion(w http.ResponseWriter, r *http.Request) bool {
	auth := r.Header.Get("Authorization")
	if auth == "" || !strings.HasPrefix(auth, "Bearer ") {
		send(w, r, http.StatusUnauthorized, "text/plain; charset=utf-8", []byte("Unauthorized\n"))
		return false
	}

	token := strings.TrimPrefix(auth, "Bearer ")
	if token != s.config.ServiceAPIToken {
		send(w, r, http.StatusForbidden, "text/plain; charset=utf-8", []byte("Forbidden\n"))
		return false
	}
	return true
}

func currentDeletionStatus(job DeletionStatus) DeletionStatus {
	if job.State == "running" {
		job.DurationMs = time.Since(job.StartedAt).Milliseconds()
	}
	return job
}

func (s *Server) handleDeletions(w http.ResponseWriter, r *http.Request) {
	jobs := make(map[string]DeletionStatus)
	state := r.URL.Query().Get("state")
	s.jobsMu.Lock()
	for host, job := range s.jobs {
		if state == "" || state == job.State {
			jobs[host] = currentDeletionStatus(job)
		}
	}
	s.jobsMu.Unlock()
	body, err := json.Marshal(jobs)
	if err != nil {
		s.logger.Error("Error marshaling deletion statuses", "error", err)
		send(w, r, http.StatusInternalServerError, "text/plain; charset=utf-8", []byte("Internal error\n"))
		return
	}
	send(w, r, http.StatusOK, "application/json; charset=utf-8", append(body, '\n'))
}

// handleDeleteHost handles starting deletions and reading their status.
func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request) {
	if !s.authorizeDeletion(w, r) {
		return
	}

	// Extract hostname from path: /api/hosts/{host}/messages or /api/hosts/{host}
	parts := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/api/hosts/"), "/")
	hostname, err := url.PathUnescape(parts[0])
	if err != nil || hostname == "" {
		send(w, r, http.StatusBadRequest, "text/plain; charset=utf-8", []byte("Bad request\n"))
		return
	}

	statusRequest := r.Method == http.MethodGet && len(parts) == 2 && parts[1] == "deletion"
	if !statusRequest && (r.Method != http.MethodDelete || (len(parts) != 1 && (len(parts) != 2 || parts[1] != "messages"))) {
		send(w, r, http.StatusNotFound, "text/plain; charset=utf-8", []byte("Not found\n"))
		return
	}
	s.jobsMu.Lock()
	if statusRequest {
		job, ok := s.jobs[hostname]
		s.jobsMu.Unlock()
		if !ok {
			// 200 with state "none", so that 404 keeps meaning "route
			// unknown or deleting disabled (no SERVICE_API_TOKEN)".
			s.sendDeletion(w, r, http.StatusOK, DeletionStatus{State: "none"})
			return
		}
		s.sendDeletion(w, r, http.StatusOK, currentDeletionStatus(job))
		return
	}
	if s.stopping {
		s.jobsMu.Unlock()
		send(w, r, http.StatusServiceUnavailable, "text/plain; charset=utf-8", []byte("Service shutting down\n"))
		return
	}
	if s.jobs[hostname].State == "running" {
		s.jobsMu.Unlock()
		send(w, r, http.StatusConflict, "text/plain; charset=utf-8", []byte("A deletion of this host is already running.\n"))
		return
	}
	deleteHostEntry := len(parts) == 1
	variant := "deleteMessages"
	if deleteHostEntry {
		variant = "removeHost"
	}
	job := DeletionStatus{State: "running", Variant: variant, StartedAt: time.Now()}
	s.jobs[hostname] = job
	s.logger.Info("Host deletion started", "hostname", hostname, "variant", variant)
	s.jobsWG.Add(1)
	s.jobsMu.Unlock()
	go s.runDeletion(hostname, deleteHostEntry, job)
	w.Header().Set("Location", "/api/hosts/"+url.PathEscape(hostname)+"/deletion")
	s.sendDeletion(w, r, http.StatusAccepted, job)
}

// DeletionProgressLogInterval is the least time between two "Host deletion
// progress" log lines of a running deletion job.
const DeletionProgressLogInterval = 30 * time.Second

func (s *Server) runDeletion(hostname string, removeHost bool, job DeletionStatus) {
	defer s.jobsWG.Done()
	var err error
	if s.dbWriter != nil {
		// The callback runs in this goroutine, after each committed batch.
		lastLog := job.StartedAt
		job.DeletedMessages, job.DeletedHistoryRows, job.HostEntryKept, err = s.dbWriter.DeleteHostMessagesProgress(s.jobsCtx, hostname, removeHost, func(messages, history int) {
			s.jobsMu.Lock()
			current := s.jobs[hostname]
			current.DeletedMessages = messages
			current.DeletedHistoryRows = history
			s.jobs[hostname] = current
			s.jobsMu.Unlock()
			if now := time.Now(); now.Sub(lastLog) >= s.progressLogInterval {
				lastLog = now
				s.logger.Info("Host deletion progress", "hostname", hostname, "variant", job.Variant,
					"deleted", messages, "deletedHistoryRows", history,
					"durationMs", now.Sub(job.StartedAt).Milliseconds())
			}
		})
	}
	if err == nil {
		err = s.jobsCtx.Err()
	}
	if err == nil && s.fileWriter != nil {
		job.DeletedFiles, err = s.fileWriter.DeleteHostFiles(hostname)
	}
	job.State = "done"
	job.DurationMs = time.Since(job.StartedAt).Milliseconds()
	if err != nil {
		job.State = "failed"
		job.Error = err.Error()
		s.logger.Error("Host deletion failed", "hostname", hostname, "variant", job.Variant, "error", err,
			"deleted", job.DeletedMessages, "deletedFiles", job.DeletedFiles,
			"deletedHistoryRows", job.DeletedHistoryRows, "durationMs", job.DurationMs)
	} else {
		s.logger.Info("Deleted host messages", "hostname", hostname, "variant", job.Variant,
			"deleted", job.DeletedMessages, "deletedFiles", job.DeletedFiles,
			"deletedHistoryRows", job.DeletedHistoryRows, "durationMs", job.DurationMs, "hostEntryKept", job.HostEntryKept)
	}
	s.jobsMu.Lock()
	s.jobs[hostname] = job
	s.jobsMu.Unlock()
}

func (s *Server) sendDeletion(w http.ResponseWriter, r *http.Request, status int, job DeletionStatus) {
	body, err := json.Marshal(job)
	if err != nil {
		s.logger.Error("Error marshaling deletion status", "error", err)
		send(w, r, http.StatusInternalServerError, "text/plain; charset=utf-8", []byte("Internal error\n"))
		return
	}
	send(w, r, status, "application/json; charset=utf-8", append(body, '\n'))
}
