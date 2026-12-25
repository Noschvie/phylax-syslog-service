// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command phylax-syslog-viewer is the read-only web GUI for the message
// database of the Phylax Syslog Service.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	// The distroless image has no time zone database; embed it so TZ works.
	_ "time/tzdata"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/auth"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/config"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/devices"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/live"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/mqtt"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/web"
)

// version is set at build time: -ldflags "-X main.version=2026.12.15".
var version = "dev"

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "version":
			fmt.Println(version)
			return
		case "healthcheck":
			os.Exit(healthcheck())
		default:
			fmt.Fprintf(os.Stderr, "unknown command %q (version, healthcheck)\n", os.Args[1])
			os.Exit(2)
		}
	}
	if err := run(); err != nil {
		slog.Error("viewer stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	slog.SetDefault(logger)

	cfg, err := config.FromEnvironment()
	if err != nil {
		return err
	}

	messages := store.New(cfg.DBPath)
	defer messages.Close()
	if err := messages.Check(context.Background()); err != nil {
		// Not fatal: the service may create the database later. Pages explain the state.
		logger.Warn("message database not available yet", "path", cfg.DBPath, "reason", err.Error())
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// One poller for all live views. It stops with the signal, which also
	// ends all open event streams, so Shutdown does not wait for them.
	broker := live.NewBroker(messages, cfg.LivePollInterval, logger)
	brokerDone := make(chan struct{})
	go func() {
		broker.Run(ctx)
		close(brokerDone)
	}()

	// Device names from the Tasmota discovery messages (MQTT). Without a
	// broker connection the viewer works too, only the names are missing.
	var deviceDirectory *devices.Directory
	var mqttState func() mqtt.State
	mqttDone := make(chan struct{})
	mqttBroker := ""
	if cfg.MQTT.Enabled() {
		mqttBroker = cfg.MQTT.Broker.String()
		deviceDirectory = devices.NewDirectory(logger)
		client := mqtt.New(cfg.MQTT, logger)
		mqttState = client.State
		go func() {
			defer close(mqttDone)
			if err := client.Run(ctx, devices.DiscoveryFilter, deviceDirectory.HandleDiscovery); err != nil {
				logger.Error("MQTT client not started, no device names", "error", err.Error())
			}
		}()
	} else {
		close(mqttDone)
	}
	if os.Getenv("DEVICES_FILE") != "" {
		logger.Warn("DEVICES_FILE is no longer supported: device names come from the Tasmota discovery via MQTT, set MQTT_BROKER")
	}

	handler := web.NewHandler(web.Dependencies{
		Store:          messages,
		Service:        service.New(cfg.ServiceURL),
		ServiceToken:   cfg.ServiceAPIToken,
		Location:       cfg.Location,
		Live:           broker,
		Auth:           auth.New(cfg.OIDC),
		Devices:        deviceDirectory,
		MQTT:           mqttState,
		HostQuietAfter: cfg.HostQuietAfter,
		BasePath:       cfg.BasePath,
		Version:        version,
		Logger:         logger,
	})

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	if !cfg.OIDC.Enabled() {
		logger.Warn("sign-in is disabled (OIDC_ISSUER_URL not set): everyone who reaches the port can read the messages")
	}

	errs := make(chan error, 1)
	go func() {
		logger.Info("Phylax Syslog Viewer started",
			"version", version, "addr", cfg.HTTPAddr, "basePath", cfg.BasePath, "database", cfg.DBPath,
			"service", cfg.ServiceURL, "timeZone", cfg.Location.String(),
			"livePollInterval", cfg.LivePollInterval.String(), "hostQuietAfter", cfg.HostQuietAfter.String(),
			"signIn", cfg.OIDC.Enabled(), "oidcIssuer", cfg.OIDC.IssuerURL, "oidcClient", cfg.OIDC.ClientID,
			"requiredRole", cfg.OIDC.RequiredRole, "mqttBroker", mqttBroker,
			"hostDeletion", cfg.OIDC.Enabled() && cfg.ServiceURL != "" && cfg.ServiceAPIToken != "")
		errs <- server.ListenAndServe()
	}()

	select {
	case err := <-errs:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		logger.Info("shutting down")
		<-brokerDone
		<-mqttDone
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
	}
	return nil
}

// healthcheck is the Docker health check of the distroless image (no shell,
// no wget): GET /healthz of the running viewer on the local port.
func healthcheck() int {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = ":8090"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid HTTP_ADDR:", err)
		return 1
	}
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "unhealthy:", resp.Status)
		return 1
	}
	return 0
}
