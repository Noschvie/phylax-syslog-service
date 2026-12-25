// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package mqtt

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/hooks/auth"
	"github.com/mochi-mqtt/server/v2/listeners"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/config"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/devices"
)

// startBroker starts an in-process broker that accepts only viewer/secret and
// returns its address. It runs until the end of the test: closing it while a
// client connects or leaves can deadlock mochi, so outages use a link instead.
func startBroker(t *testing.T) (*mochi.Server, string) {
	t.Helper()
	server := mochi.New(&mochi.Options{InlineClient: true, Logger: slog.New(slog.DiscardHandler)})
	if err := server.AddHook(new(auth.Hook), &auth.Options{Ledger: &auth.Ledger{
		Auth: auth.AuthRules{{Username: "viewer", Password: "secret", Allow: true}},
	}}); err != nil {
		t.Fatal(err)
	}
	tcp := listeners.NewTCP(listeners.Config{ID: "tcp", Address: "127.0.0.1:0"})
	if err := server.AddListener(tcp); err != nil {
		t.Fatal(err)
	}
	if err := server.Serve(); err != nil {
		t.Fatal(err)
	}
	return server, tcp.Address()
}

// link is a TCP connection to the broker that the test can cut.
type link struct {
	addr, broker string
	listener     net.Listener
	mu           sync.Mutex
	conns        []net.Conn
}

// newLink reserves an address; nothing listens there until up.
func newLink(t *testing.T, broker string) *link {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener.Close()
	return &link{addr: listener.Addr().String(), broker: broker}
}

func (l *link) up(t *testing.T) {
	t.Helper()
	listener, err := net.Listen("tcp", l.addr)
	if err != nil {
		t.Fatal(err)
	}
	l.listener = listener
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			server, err := net.Dial("tcp", l.broker)
			if err != nil {
				client.Close()
				continue
			}
			l.mu.Lock()
			l.conns = append(l.conns, client, server)
			l.mu.Unlock()
			for _, pair := range [][2]net.Conn{{client, server}, {server, client}} {
				go func() {
					_, _ = io.Copy(pair[0], pair[1])
					pair[0].Close()
				}()
			}
		}
	}()
}

func (l *link) down() {
	l.listener.Close()
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, conn := range l.conns {
		conn.Close()
	}
	l.conns = nil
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

	server, address := startBroker(t)
	connection := newLink(t, address)
	addr := connection.addr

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
	client := New(cfg, logger)
	if s := client.State(); s.Phase != Connecting || s.Broker != "mqtt://"+addr {
		t.Errorf("state before Run = %+v", s)
	}
	inPhase := func(want Phase) func() bool { return func() bool { return client.State().Phase == want } }
	go func() { done <- client.Run(ctx, devices.DiscoveryFilter, directory.HandleDiscovery) }()
	eventually(t, "failed first attempt", inPhase(Disconnected))
	outage := client.State()
	if outage.Error == "" {
		t.Error("no error for the failed attempt")
	}
	time.Sleep(3 * retryDelay)
	if since := client.State().Since; !since.Equal(outage.Since) {
		t.Errorf("retries moved the start of the outage from %v to %v", outage.Since, since)
	}

	announce(t, server, "A1", `{"hn":"tasmota-A1","dn":"Garden"}`)
	connection.up(t)
	eventually(t, "retained message", name("Garden"))
	if s := client.State(); s.Phase != Connected || s.Error != "" || !s.Since.After(outage.Since) {
		t.Errorf("state after connecting = %+v", s)
	}
	announce(t, server, "A1", `{"hn":"tasmota-A1","dn":"Terrace"}`)
	eventually(t, "changed name", name("Terrace"))

	connection.down()
	eventually(t, "connection loss", inPhase(Disconnected))
	if !name("Terrace")() {
		t.Error("name lost with the connection")
	}
	announce(t, server, "A1", `{"hn":"tasmota-A1","dn":"Pool"}`)
	connection.up(t)
	defer connection.down()
	eventually(t, "message after reconnect", name("Pool"))
	eventually(t, "state after reconnect", inPhase(Connected))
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
		done <- New(cfg, slog.New(slog.DiscardHandler)).Run(ctx, devices.DiscoveryFilter, func(string, []byte) {})
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

// A refused login is a disconnected state with the reason, without the password.
func TestRefusedLogin(t *testing.T) {
	_, addr := startBroker(t)
	client := New(config.MQTTConfig{
		Broker: &url.URL{Scheme: "mqtt", Host: addr}, Username: "viewer", Password: "wrong-pass", ClientID: "test",
	}, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- client.Run(ctx, devices.DiscoveryFilter, func(string, []byte) {}) }()
	eventually(t, "refused login", func() bool { return client.State().Phase == Disconnected })
	if s := client.State(); s.Error == "" || strings.Contains(s.Error, "wrong-pass") {
		t.Errorf("error = %q", s.Error)
	}
	cancel()
	<-done
}

// Errors of an earlier connection arrive late: they must not mark the new
// connection as failed.
func TestLateErrorsOfAnEarlierConnection(t *testing.T) {
	client := New(config.MQTTConfig{Broker: &url.URL{Scheme: "mqtt", Host: "broker:1883"}}, slog.New(slog.DiscardHandler))
	client.setPhase(Connected, "")
	first := client.State().Since
	client.setSubscribeError(first, "not authorized")
	if s := client.State(); s.SubscribeError != "not authorized" {
		t.Errorf("subscription error not recorded: %+v", s)
	}
	client.setError("closed by the broker")
	client.setPhase(Disconnected, "")
	if s := client.State(); s.Error != "closed by the broker" || s.SubscribeError != "" {
		t.Errorf("state after the loss = %+v", s)
	}
	time.Sleep(time.Millisecond)
	client.setPhase(Connected, "")
	client.setSubscribeError(first, "timeout")
	if s := client.State(); s.Error != "" || s.SubscribeError != "" {
		t.Errorf("state of the new connection = %+v", s)
	}
}
