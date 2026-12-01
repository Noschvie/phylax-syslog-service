// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"os"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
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
		logger.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	logger.Info("phylax-syslog-service started",
		"version", Version,
		"logFormat", cfg.LogFormat,
		"logLevel", cfg.LogLevel,
		"syslogPort", cfg.SyslogPort,
	)

	// Start the service
	ctx := context.Background()
	_ = ctx // TODO: use in signal handling

	// TODO: implement service startup
	logger.Info("phylax-syslog-service initialization complete")

	// TODO: add signal handling and graceful shutdown
	select {}
}
