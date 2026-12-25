// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package mqtt

import (
	"context"
	"log/slog"
	"net"
	"net/url"
	"testing"
	"time"

	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/config"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/devices"
)

// startBroker starts an in-process broker that accepts only viewer/secret.
func startBroker(t *testing.T, addr string) *mochi.Server {
	t.Helper()
	server := mochi.New(&mochi.Options{InlineClient: true, Logger: slog.New(slog.DiscardHandler)})
	if err := server.AddHook(new(auth.Hook), &auth.Options{Ledger: &auth.Ledger{
		Auth: auth.AuthRules{{Username: "viewer", Password: "secret", Allow: true}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := server.AddListener(listeners.NewTCP(listeners.Config{ID: "tcp", Address: addr})); err != nil {
		t.Fatal(err)
	}
	if err := server.Serve(); err != nil {
		t.Fatal(err)
	}
	return server
}

func announce(t *testing.T, server *mochi.Server, mac, payload string) {
	t.Helper()
	if err := server.Publish("tasmota/discovery/"+mac+"/config", []byte(payload), true, 0); err != nil {
		t.Fatal(err)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timeout: %s", what)
}

// The viewer starts without a broker, reads the retained messages once it
// appears, follows changes, keeps the names during an outage and subscribes
// again afterwards.
func TestDiscoveryOverBroker(t *testing.T) {
	previous := retryDelay
	retryDelay = 50 * time.Millisecond
	defer func() { retryDelay = previous }()

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	listener.Close()

	logger := slog.New(slog.DiscardHandler)
	directory := devices.NewDirectory(logger)
	name := func(want string) func() bool {
		return func() bool {
			device, _ := directory.Lookup("tasmota-A1", "")
			return device.DeviceName == want
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	cfg := config.MQTTConfig{
		Broker: &url.URL{Scheme: "mqtt", Host: addr}, Username: "viewer", Password: "secret", ClientID: "test",
	}
	go func() { done <- Run(ctx, cfg, devices.DiscoveryFilter, directory.HandleDiscovery, logger) }()
	time.Sleep(3 * retryDelay) // first attempts fail

	server := startBroker(t, addr)
	announce(t, server, "A1", `{"hn":"tasmota-A1","dn":"Garden"}`)
	eventually(t, "retained message", name("Garden"))
	announce(t, server, "A1", `{"hn":"tasmota-A1","dn":"Terrace"}`)
	eventually(t, "changed name", name("Terrace"))

	server.Close()
	if !name("Terrace")() {
		t.Error("name lost with the connection")
	}
	server = startBroker(t, addr)
	defer server.Close()
	announce(t, server, "A1", `{"hn":"tasmota-A1","dn":"Pool"}`)
	eventually(t, "message after reconnect", name("Pool"))
	announce(t, server, "A1", "")
	eventually(t, "removed device", func() bool { return directory.Len() == 0 })

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

// Without a reachable broker Run must still stop with its context.
func TestRunStopsWithoutBroker(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	cfg := config.MQTTConfig{Broker: &url.URL{Scheme: "mqtt", Host: "127.0.0.1:1"}, ClientID: "test"}
	go func() {
		done <- Run(ctx, cfg, devices.DiscoveryFilter, func(string, []byte) {}, slog.New(slog.DiscardHandler))
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}
