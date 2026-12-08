// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/database"
	"github.com/noschvie/phylax-syslog-service/internal/dispatcher"
	"github.com/noschvie/phylax-syslog-service/internal/health"
	"github.com/noschvie/phylax-syslog-service/internal/heartbeat"
	"github.com/noschvie/phylax-syslog-service/internal/httpapi"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/metrics"
	"github.com/noschvie/phylax-syslog-service/internal/receiver"
	"github.com/noschvie/phylax-syslog-service/internal/retention"
	"github.com/noschvie/phylax-syslog-service/internal/writer"
)

// Version is set at build time via -ldflags
var Version = "dev"

func main() {
	// Handle subcommands first
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Println(Version)
			os.Exit(0)
		case "healthcheck":
			// Docker HEALTHCHECK: the distroless image has no shell or wget
			os.Exit(healthcheck())
		}
	}

	// The image sets APP_VERSION from the image tag (same as the Node.js
	// service); a version baked in via -ldflags takes precedence.
	if v := os.Getenv("APP_VERSION"); Version == "dev" && v != "" {
		Version = v
	}

	// .env first, so LOG_FORMAT and LOG_LEVEL from it apply to the logger
	config.LoadEnvFile()

	// Initialize logger
	logger, err := logging.NewLogger()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to initialize logger: %v\n", err)
		os.Exit(1)
	}

	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		logger.Error("failed to load configuration", logging.Any("error", err))
		os.Exit(1)
	}

	logger.Info("phylax-syslog-service starting",
		logging.Any("version", Version),
		logging.Any("logFormat", cfg.LogFormat),
		logging.Any("logLevel", cfg.LogLevel),
		logging.Any("syslogPort", cfg.SyslogPort))

	// Create context for graceful shutdown
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Set up signal handling
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGTERM, syscall.SIGINT)

	// Initialize components
	fileWriter := writer.New(cfg, logger)
	dbWriter := database.New(cfg, logger)
	disp := dispatcher.New(cfg, logger, fileWriter, dbWriter)
	rcv := receiver.New(cfg, logger, disp.HandleMessage)
	logRetention := retention.New(cfg, logger)

	// /health reports "startup: fail" until every component is started
	var ready atomic.Bool
	startTime := time.Now()
	getHealth := func() health.Report {
		snapshot := health.Snapshot{
			Ready:         ready.Load(),
			UDPListening:  rcv.IsRunning(),
			UDPPort:       cfg.SyslogPort,
			LogDir:        cfg.SyslogLogDir,
			FlushInterval: time.Duration(cfg.SyslogFlushInterval) * time.Millisecond,
			Storage:       fileWriter.StorageStatus(),
			Loggers:       fileWriter.Status(),
			Retention:     logRetention.Status(),
		}
		if cfg.SyslogDBEnabled {
			dbStatus := dbWriter.HealthStatus()
			snapshot.Database = &dbStatus
		}
		return health.Evaluate(snapshot, Version, time.Since(startTime), time.Now())
	}
	metrics.RegisterState(metrics.State{
		UDPStats: func() (float64, float64, bool) {
			if !rcv.IsRunning() {
				return 0, 0, false
			}
			stats, ok := receiver.ReadUDPSocketStats(cfg.SyslogPort)
			return float64(stats.Drops), float64(stats.QueuedBytes), ok
		},
		UDPReceiveBuffer: rcv.ReceiveBufferBytes,
		BufferedLines:    func() float64 { return float64(fileWriter.BufferedLines()) },
		LastFlushUnix: func() float64 {
			if at := fileWriter.StorageStatus().LastFlushAt; at != nil {
				return float64(at.UnixMilli()) / 1000
			}
			return 0
		},
		LoggersActive:    func() float64 { return float64(fileWriter.Status().Active) },
		LoggersMax:       func() float64 { return float64(cfg.SyslogMaxLoggers) },
		CompressionQueue: func() float64 { return float64(fileWriter.StorageStatus().CompressionQueueLength) },
		DBPendingRows:    func() float64 { return float64(dbWriter.PendingRows()) },
		DBSizeBytes: func() float64 {
			if !cfg.SyslogDBEnabled {
				return 0
			}
			return float64(dbWriter.SizeBytes())
		},
		Version: Version,
	})
	httpServer := httpapi.NewServer(cfg, logger, getHealth, metrics.Registry, fileWriter, dbWriter)

	// Start file writer
	if err := fileWriter.Start(); err != nil {
		logger.Error("failed to start file writer", logging.Any("error", err))
		os.Exit(1)
	}

	// Delete expired rotated files now and daily
	logRetention.Start()

	// Start database writer (if enabled)
	if cfg.SyslogDBEnabled {
		if err := dbWriter.Start(); err != nil {
			logger.Error("failed to start database writer", logging.Any("error", err))
			os.Exit(1)
		}
		logger.Info("database writer started",
			logging.Any("path", cfg.SyslogDBPath))
	}

	// Start receiver
	if err := rcv.Start(ctx); err != nil {
		logger.Error("failed to start receiver", logging.Any("error", err))
		os.Exit(1)
	}
	logger.Info("syslog receiver started",
		logging.Any("port", cfg.SyslogPort))

	// Start HTTP server
	go func() {
		listenAddr := fmt.Sprintf("%s:%d", cfg.HealthHost, cfg.HealthPort)
		logger.Info("http server starting",
			logging.Any("address", listenAddr))

		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("http server error", logging.Any("error", err))
		}
	}()

	// Heartbeat for external monitoring (HEARTBEAT_ENABLED)
	heartbeatSender := heartbeat.New(cfg, logger)
	heartbeatSender.Start()

	ready.Store(true)

	// Log the exact message the test helper expects
	logger.Info("phylax-syslog-service started")

	// Start periodic flush (every 100ms for responsive file I/O in tests, 1s in production)
	flushInterval := 100 * time.Millisecond
	if cfg.SyslogFlushInterval > 0 {
		flushInterval = time.Duration(cfg.SyslogFlushInterval) * time.Millisecond
	}
	flushTicker := time.NewTicker(flushInterval)
	defer flushTicker.Stop()

	go func() {
		for range flushTicker.C {
			if err := disp.Flush(); err != nil {
				logger.Error("periodic flush failed", logging.Any("error", err))
			}
		}
	}()

	// Wait for shutdown signal
	var wg sync.WaitGroup
	var exitCode int = 1
	wg.Add(1)
	go func() {
		defer wg.Done()
		sig := <-sigChan
		logger.Info("received signal",
			logging.Any("signal", strings.ToUpper(sig.String())))

		// Stop periodic flush and heartbeat
		flushTicker.Stop()
		heartbeatSender.Stop()

		// Graceful shutdown: cancel context, close services
		cancel()

		// Stop deletion jobs while their database and file writers are still open.
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer shutdownCancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.Error("error shutting down http server", logging.Any("error", err))
		}
		logger.Debug("http server shutdown")

		// Final flush before closing
		if err := disp.Flush(); err != nil {
			logger.Error("error flushing dispatcher", logging.Any("error", err))
		}
		logger.Debug("dispatcher flushed")

		// Close receiver (stop accepting new messages)
		if err := rcv.Stop(); err != nil {
			logger.Error("error stopping receiver", logging.Any("error", err))
		}
		logger.Debug("receiver stopped")

		// Stop dispatcher (closes file writer)
		if err := disp.Stop(); err != nil {
			logger.Error("error stopping dispatcher", logging.Any("error", err))
		}
		logger.Debug("dispatcher stopped")

		// Stop the scheduled cleanup
		logRetention.Stop()

		logger.Info("graceful shutdown complete")
		if err := logger.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "failed to close service log file: %v\n", err)
		}
		exitCode = 0
	}()

	// Keep the service running
	wg.Wait()
	os.Exit(exitCode)
}

// healthcheck queries the service's own /health endpoint, prints the report
// (Docker keeps it in the health log: docker inspect, .State.Health.Log) and
// returns the process exit code: 0 for HTTP 200, 1 otherwise (503 = a check
// failed). The image has no shell, so this is also the way to see the report
// from inside: docker exec phylax-syslog /phylax-syslog-service healthcheck
func healthcheck() int {
	port := os.Getenv("HEALTH_PORT")
	if port == "" {
		port = "8091"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/health")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	io.Copy(os.Stdout, resp.Body)
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "health status", resp.StatusCode)
		return 1
	}
	return 0
}
