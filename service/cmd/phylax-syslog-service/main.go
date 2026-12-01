// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/database"
	"github.com/noschvie/phylax-syslog-service/internal/dispatcher"
	"github.com/noschvie/phylax-syslog-service/internal/httpapi"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/receiver"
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
			// TODO: implement health check command
			os.Exit(0)
		}
	}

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
	httpServer := httpapi.NewServer(cfg, logger)

	// Start file writer
	if err := fileWriter.Start(); err != nil {
		logger.Error("failed to start file writer", logging.Any("error", err))
		os.Exit(1)
	}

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

		// Stop periodic flush
		flushTicker.Stop()

		// Graceful shutdown: cancel context, close services
		cancel()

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

		// Close HTTP server with timeout
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()

		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.Error("error shutting down http server", logging.Any("error", err))
		}
		logger.Debug("http server shutdown")

		logger.Info("graceful shutdown complete")
		exitCode = 0
	}()

	// Keep the service running
	wg.Wait()
	os.Exit(exitCode)
}
