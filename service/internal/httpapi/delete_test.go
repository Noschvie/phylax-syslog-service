// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/database"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/message"
	"github.com/noschvie/phylax-syslog-service/internal/metrics"
	dto "github.com/prometheus/client_model/go"
)

type observedDeleter struct {
	writer *database.Writer
	batch  func(context.Context)
	once   sync.Once
}

func (d *observedDeleter) DeleteHostMessagesProgress(ctx context.Context, host string, remove bool, progress func(int, int)) (int, int, bool, error) {
	return d.writer.DeleteHostMessagesProgress(ctx, host, remove, func(messages, history int) {
		progress(messages, history)
		if messages >= database.RetentionBatchSize {
			d.once.Do(func() { d.batch(ctx) })
		}
	})
}

func deletionRequest(s *Server, method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec
}

func deletionStatus(t *testing.T, s *Server, host string) DeletionStatus {
	t.Helper()
	rec := deletionRequest(s, http.MethodGet, "/api/hosts/"+host+"/deletion", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
	var job DeletionStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &job); err != nil {
		t.Fatal(err)
	}
	return job
}

func TestDeletionRoutes(t *testing.T) {
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}
	for _, token := range []string{"", "secret"} {
		s := NewServer(&config.Config{ServiceAPIToken: token}, log, nil, nil, nil, nil)
		for _, method := range []string{http.MethodGet, http.MethodDelete} {
			path := "/api/hosts/host"
			if method == http.MethodGet {
				path += "/deletion"
			}
			for _, auth := range []string{"", "wrong", "secret"} {
				want := http.StatusNotFound
				if token != "" {
					switch auth {
					case "":
						want = http.StatusUnauthorized
					case "wrong":
						want = http.StatusForbidden
					case "secret":
						want = http.StatusOK // GET without a job: state "none"
						if method == http.MethodDelete {
							want = http.StatusAccepted
						}
					}
				}
				if rec := deletionRequest(s, method, path, auth); rec.Code != want {
					t.Errorf("%s %s token=%q auth=%q: %d, want %d", method, path, token, auth, rec.Code, want)
				}
			}
		}
		for _, path := range []string{"/api/hosts/", "/api/hosts/host/unknown", "/api/hosts/host/messages/extra"} {
			if rec := deletionRequest(s, http.MethodDelete, path, "secret"); rec.Code == http.StatusAccepted {
				t.Errorf("accepted invalid path %q", path)
			}
		}
		if err := s.Shutdown(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDeletionStatusWithoutJob(t *testing.T) {
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}
	s := NewServer(&config.Config{ServiceAPIToken: "secret"}, log, nil, nil, nil, nil)
	defer s.Shutdown(context.Background())
	rec := deletionRequest(s, http.MethodGet, "/api/hosts/never-deleted/deletion", "secret")
	if rec.Code != http.StatusOK {
		t.Fatalf("status without job: %d", rec.Code)
	}
	if body := strings.TrimSpace(rec.Body.String()); body != `{"deletedMessages":0,"deletedFiles":0,"deletedHistoryRows":0,"durationMs":0,"state":"none"}` {
		t.Fatalf("status without job: %s", body)
	}
}

func TestDeletionCollection(t *testing.T) {
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}
	disabled := NewServer(&config.Config{}, log, nil, nil, nil, nil)
	defer disabled.Shutdown(context.Background())
	if rec := deletionRequest(disabled, http.MethodGet, "/api/deletions", "secret"); rec.Code != http.StatusNotFound {
		t.Fatalf("disabled: %d", rec.Code)
	}
	s := NewServer(&config.Config{ServiceAPIToken: "secret"}, log, nil, nil, nil, nil)
	defer s.Shutdown(context.Background())
	for token, want := range map[string]int{"": http.StatusUnauthorized, "wrong": http.StatusForbidden} {
		if rec := deletionRequest(s, http.MethodGet, "/api/deletions", token); rec.Code != want {
			t.Errorf("token %q: %d, want %d", token, rec.Code, want)
		}
	}
	if rec := deletionRequest(s, http.MethodGet, "/api/deletions", "secret"); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "{}" || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("empty collection: %d %s", rec.Code, rec.Body.String())
	}
	started := time.Now().Add(-2 * time.Second)
	s.jobsMu.Lock()
	s.jobs["a/b"] = DeletionStatus{State: "running", Variant: "removeHost", StartedAt: started, DeleteResponse: DeleteResponse{DeletedMessages: 42}}
	s.jobs["finished"] = DeletionStatus{State: "done", Variant: "deleteMessages", StartedAt: started, DeleteResponse: DeleteResponse{DeletedFiles: 3, DurationMs: 123}}
	s.jobsMu.Unlock()
	for _, tc := range []struct {
		path string
		size int
	}{{"/api/deletions", 2}, {"/api/deletions?state=running", 1}} {
		rec := deletionRequest(s, http.MethodGet, tc.path, "secret")
		var jobs map[string]DeletionStatus
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", tc.path, rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &jobs); err != nil {
			t.Fatal(err)
		}
		if len(jobs) != tc.size || jobs["a/b"].State != "running" || jobs["a/b"].DeletedMessages != 42 || jobs["a/b"].DurationMs < 2000 {
			t.Fatalf("%s: %+v", tc.path, jobs)
		}
		if tc.size == 2 && (jobs["finished"].State != "done" || jobs["finished"].DeletedFiles != 3 || jobs["finished"].DurationMs != 123) {
			t.Fatalf("finished job: %+v", jobs["finished"])
		}
	}
}

func deletedMetric(t *testing.T) float64 {
	t.Helper()
	var metric dto.Metric
	if err := metrics.DBRowsDeleted.Write(&metric); err != nil {
		t.Fatal(err)
	}
	return metric.GetCounter().GetValue()
}

func TestDeletionVariantsAndEscapedHost(t *testing.T) {
	log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))}
	s := NewServer(&config.Config{ServiceAPIToken: "secret"}, log, nil, nil, nil, nil)
	defer s.Shutdown(context.Background())
	for _, variant := range []string{"deleteMessages", "removeHost"} {
		path := "/api/hosts/a%20b%2Fc"
		if variant == "deleteMessages" {
			path += "/messages"
		}
		rec := deletionRequest(s, http.MethodDelete, path, "secret")
		if rec.Code != http.StatusAccepted || rec.Header().Get("Location") != "/api/hosts/a%20b%2Fc/deletion" {
			t.Fatalf("start deletion: %d %v", rec.Code, rec.Header())
		}
		s.jobsWG.Wait()
		if job := deletionStatus(t, s, "a%20b%2Fc"); job.State != "done" || job.Variant != variant || job.Error != "" {
			t.Fatalf("status: %+v", job)
		}
	}
}

func TestDeletionJobLifecycle(t *testing.T) {
	for _, shutdown := range []bool{false, true} {
		t.Run(map[bool]string{false: "request cancellation", true: "shutdown"}[shutdown], func(t *testing.T) {
			var logs bytes.Buffer
			log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(&logs, nil))}
			cfg := &config.Config{
				ServiceAPIToken: "secret", SyslogDBPath: filepath.Join(t.TempDir(), "syslog.db"),
				SyslogDBFlushInterval: 3600000,
			}
			dbw := database.New(cfg, log)
			if err := dbw.Start(); err != nil {
				t.Fatal(err)
			}
			defer dbw.Stop()
			const total = database.RetentionBatchSize*2 + 17
			for i := 0; i < total; i++ {
				dbw.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: test", time.Now(), ""))
			}
			if _, err := dbw.Flush(); err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite", cfg.SyslogDBPath)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			count := func(query string) int {
				t.Helper()
				var n int
				if err := db.QueryRow(query).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			history := count("SELECT count(*) FROM message_stats_history")
			firstBatch := make(chan struct{})
			release := make(chan struct{})
			s := NewServer(cfg, log, nil, nil, nil, dbw)
			s.dbWriter = &observedDeleter{writer: dbw, batch: func(ctx context.Context) {
				close(firstBatch)
				select {
				case <-release:
				case <-ctx.Done():
				}
			}}
			defer s.Shutdown(context.Background())
			before := deletedMetric(t)
			requestCtx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req := httptest.NewRequest(http.MethodDelete, "/api/hosts/host-a", nil).WithContext(requestCtx)
			req.Header.Set("Authorization", "Bearer secret")
			rec := httptest.NewRecorder()
			s.ServeHTTP(rec, req)
			if rec.Code != http.StatusAccepted {
				t.Fatalf("delete: %d %s", rec.Code, rec.Body.String())
			}
			select {
			case <-firstBatch:
			case <-time.After(5 * time.Second):
				t.Fatal("job never reached first batch")
			}
			cancel()
			job := deletionStatus(t, s, "host-a")
			if job.State != "running" || job.Variant != "removeHost" || job.DeletedMessages != database.RetentionBatchSize || job.StartedAt.IsZero() {
				t.Fatalf("running status: %+v", job)
			}
			if rec := deletionRequest(s, http.MethodDelete, "/api/hosts/host-a/messages", "secret"); rec.Code != http.StatusConflict {
				t.Fatalf("concurrent delete: %d", rec.Code)
			}
			if shutdown {
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				if err := s.Shutdown(ctx); err != nil {
					t.Fatal(err)
				}
			} else {
				close(release)
			}
			deadline := time.Now().Add(5 * time.Second)
			for {
				job = deletionStatus(t, s, "host-a")
				if job.State != "running" {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("job did not finish")
				}
				time.Sleep(time.Millisecond)
			}
			wantDeleted := total
			if shutdown {
				wantDeleted = database.RetentionBatchSize
				if job.State != "failed" || !strings.Contains(job.Error, "canceled") {
					t.Fatalf("shutdown status: %+v", job)
				}
				if got := count("SELECT message_count FROM hosts WHERE hostname = 'host-a'"); got != total-wantDeleted {
					t.Fatalf("message_count=%d want %d", got, total-wantDeleted)
				}
			} else {
				if job.State != "done" || job.Error != "" || job.DeletedHistoryRows != history {
					t.Fatalf("completed status: %+v", job)
				}
				if count("SELECT count(*) FROM hosts") != 0 || count("SELECT count(*) FROM message_stats_history") != 0 {
					t.Fatal("host or history left behind")
				}
			}
			if job.DeletedMessages != wantDeleted || count("SELECT count(*) FROM messages") != total-wantDeleted {
				t.Fatalf("incorrect message totals: %+v", job)
			}
			if got := deletedMetric(t) - before; got != float64(wantDeleted) {
				t.Fatalf("metric delta=%v want %d", got, wantDeleted)
			}
			// Joining jobs also makes the log buffer safe to read.
			s.jobsWG.Wait()
			finished, other := "Deleted host messages", "Host deletion failed"
			if shutdown {
				finished, other = other, finished
			}
			if !strings.Contains(logs.String(), "Host deletion started") || !strings.Contains(logs.String(), finished) {
				t.Fatalf("missing lifecycle logs: %s", logs.String())
			}
			if strings.Contains(logs.String(), other) {
				t.Fatalf("%q logged for a %s job: %s", other, job.State, logs.String())
			}
			if shutdown && !strings.Contains(logs.String(), "deleted=5000") {
				t.Fatalf("partial count not logged: %s", logs.String())
			}
			if !shutdown {
				rec := deletionRequest(s, http.MethodDelete, "/api/hosts/host-a/messages", "secret")
				if rec.Code != http.StatusAccepted {
					t.Fatalf("new job after completion: %d", rec.Code)
				}
			}
		})
	}
}

func TestDeletionLogsProgressAtMostOncePerInterval(t *testing.T) {
	for name, interval := range map[string]time.Duration{"every batch": 0, "default": DeletionProgressLogInterval} {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			log := &logging.Logger{Logger: slog.New(slog.NewTextHandler(&logs, nil))}
			cfg := &config.Config{
				ServiceAPIToken: "secret", SyslogDBPath: filepath.Join(t.TempDir(), "syslog.db"),
				SyslogDBFlushInterval: 3600000,
			}
			dbw := database.New(cfg, log)
			if err := dbw.Start(); err != nil {
				t.Fatal(err)
			}
			defer dbw.Stop()
			for i := 0; i < database.RetentionBatchSize*2+1; i++ {
				dbw.Add(message.Parse("<134>Dec  1 12:00:00 host-a app: test", time.Now(), ""))
			}
			if _, err := dbw.Flush(); err != nil {
				t.Fatal(err)
			}
			s := NewServer(cfg, log, nil, nil, nil, dbw)
			s.progressLogInterval = interval
			if rec := deletionRequest(s, http.MethodDelete, "/api/hosts/host-a/messages", "secret"); rec.Code != http.StatusAccepted {
				t.Fatalf("delete: %d", rec.Code)
			}
			s.jobsWG.Wait()
			if err := s.Shutdown(context.Background()); err != nil {
				t.Fatal(err)
			}
			lines := strings.Count(logs.String(), "Host deletion progress")
			if interval == 0 {
				// One line per committed batch: 5000, 10000, 10001.
				if lines != 3 || !strings.Contains(logs.String(), "deleted=10000") {
					t.Fatalf("%d progress lines: %s", lines, logs.String())
				}
			} else if lines != 0 {
				t.Fatalf("progress logged within the interval: %s", logs.String())
			}
		})
	}
}
