// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package heartbeat

import (
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
)

func testLogger() *logging.Logger {
	return &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestPayload(t *testing.T) {
	at := time.Date(2026, 12, 1, 13, 4, 5, 6_000_000, time.FixedZone("CET", 3600))
	want := "HEARTBEAT|7|2026-12-01T12:04:05.006Z|phylax-syslog-service"
	if got := Payload(7, at); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func listen(t *testing.T) (*net.UDPConn, int) {
	t.Helper()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn, conn.LocalAddr().(*net.UDPAddr).Port
}

func receive(t *testing.T, conn *net.UDPConn) string {
	t.Helper()
	buf := make([]byte, 512)
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err := conn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("no heartbeat received: %v", err)
	}
	return string(buf[:n])
}

func TestSendsImmediatelyThenPeriodically(t *testing.T) {
	conn, port := listen(t)
	s := New(&config.Config{
		HeartbeatEnabled:     true,
		HeartbeatPort:        port,
		HeartbeatInterval:    50,
		HeartbeatDestination: "127.0.0.1",
	}, testLogger())
	start := time.Now()
	s.Start()
	defer s.Stop()

	for i := 1; i <= 3; i++ {
		fields := strings.Split(receive(t, conn), "|")
		if len(fields) != 4 || fields[0] != "HEARTBEAT" || fields[3] != ServiceName {
			t.Fatalf("unexpected payload %v", fields)
		}
		if fields[1] != []string{"", "1", "2", "3"}[i] {
			t.Fatalf("heartbeat %d has count %s", i, fields[1])
		}
		if _, err := time.Parse("2006-01-02T15:04:05.000Z", fields[2]); err != nil {
			t.Fatalf("bad timestamp %q", fields[2])
		}
		if i == 1 && time.Since(start) > 40*time.Millisecond {
			t.Fatal("first heartbeat must be sent right after start")
		}
	}
}

func TestStopEndsSending(t *testing.T) {
	conn, port := listen(t)
	s := New(&config.Config{
		HeartbeatEnabled: true, HeartbeatPort: port, HeartbeatInterval: 20, HeartbeatDestination: "127.0.0.1",
	}, testLogger())
	s.Start()
	receive(t, conn)
	s.Stop()
	s.Stop() // idempotent

	// Drain what was sent before Stop, then expect silence
	conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	buf := make([]byte, 512)
	for {
		if _, _, err := conn.ReadFromUDP(buf); err != nil {
			break
		}
	}
	conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if _, _, err := conn.ReadFromUDP(buf); err == nil {
		t.Fatal("heartbeat received after Stop")
	}
}

func TestDisabledSendsNothing(t *testing.T) {
	conn, port := listen(t)
	s := New(&config.Config{HeartbeatEnabled: false, HeartbeatPort: port, HeartbeatInterval: 10, HeartbeatDestination: "127.0.0.1"}, testLogger())
	s.Start()
	s.Stop()
	conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
	if _, _, err := conn.ReadFromUDP(make([]byte, 64)); err == nil {
		t.Fatal("disabled sender must not send")
	}
}

func TestUnresolvableDestinationDoesNotStop(t *testing.T) {
	s := New(&config.Config{
		HeartbeatEnabled: true, HeartbeatPort: 9, HeartbeatInterval: 10, HeartbeatDestination: "no-such-host.invalid",
	}, testLogger())
	s.Start()
	time.Sleep(50 * time.Millisecond)
	s.Stop()
}
