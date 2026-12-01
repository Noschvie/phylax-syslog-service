// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package heartbeat sends periodic UDP heartbeat datagrams for external
// monitoring (port of src/heartbeat/heartbeatSender.js).
package heartbeat

import (
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
)

// ServiceName is the last field of every heartbeat.
const ServiceName = "phylax-syslog-service"

// defaultInterval is used when HEARTBEAT_INTERVAL is not positive.
const defaultInterval = 5 * time.Second

// Payload returns the heartbeat datagram:
// HEARTBEAT|<count>|<ISO timestamp UTC>|phylax-syslog-service
func Payload(count uint64, at time.Time) string {
	return fmt.Sprintf("HEARTBEAT|%d|%s|%s", count, at.UTC().Format("2006-01-02T15:04:05.000Z"), ServiceName)
}

// Sender sends a heartbeat right after Start and then every
// HEARTBEAT_INTERVAL to HEARTBEAT_DESTINATION:HEARTBEAT_PORT.
type Sender struct {
	config *config.Config
	logger *logging.Logger

	conn  *net.UDPConn
	count uint64
	stop  chan struct{}
	done  chan struct{}
	once  sync.Once
}

// New creates a Sender; call Start to run it.
func New(cfg *config.Config, logger *logging.Logger) *Sender {
	return &Sender{config: cfg, logger: logger}
}

// Start begins sending when HEARTBEAT_ENABLED=true. Errors are logged and
// never stop the service.
func (s *Sender) Start() {
	if !s.config.HeartbeatEnabled {
		s.logger.Debug("Heartbeat monitoring is disabled")
		return
	}

	interval := time.Duration(s.config.HeartbeatInterval) * time.Millisecond
	if interval <= 0 {
		s.logger.Warn("HEARTBEAT_INTERVAL must be positive, using the default",
			logging.Any("interval", s.config.HeartbeatInterval),
			logging.Any("default", defaultInterval.Milliseconds()))
		interval = defaultInterval
	}

	conn, err := net.ListenUDP("udp4", nil)
	if err != nil {
		s.logger.Warn("Failed to open heartbeat socket, heartbeat disabled", logging.Any("error", err))
		return
	}
	s.conn = conn

	s.logger.Info("Starting heartbeat sender",
		logging.Any("destination", s.config.HeartbeatDestination),
		logging.Any("port", s.config.HeartbeatPort),
		logging.Any("interval", interval.Milliseconds()))

	s.stop = make(chan struct{})
	s.done = make(chan struct{})
	go s.loop(interval)
}

func (s *Sender) loop(interval time.Duration) {
	defer close(s.done)

	s.send()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-ticker.C:
			s.send()
		}
	}
}

// send sends one heartbeat. The destination is resolved on every send, so a
// changed DNS entry is followed and a failed lookup only skips one heartbeat.
func (s *Sender) send() {
	s.count++
	addr, err := net.ResolveUDPAddr("udp4",
		net.JoinHostPort(s.config.HeartbeatDestination, strconv.Itoa(s.config.HeartbeatPort)))
	if err != nil {
		s.logger.Warn("Failed to send heartbeat", logging.Any("error", err))
		return
	}
	if _, err := s.conn.WriteToUDP([]byte(Payload(s.count, time.Now())), addr); err != nil {
		s.logger.Warn("Failed to send heartbeat", logging.Any("error", err))
		return
	}
	s.logger.Debug("Heartbeat sent", logging.Any("count", s.count))
}

// Stop ends sending and closes the socket. Safe to call more than once and
// when the sender was never started.
func (s *Sender) Stop() {
	if s.stop == nil {
		return
	}
	s.once.Do(func() {
		close(s.stop)
		<-s.done
		s.conn.Close()
		s.logger.Info("Heartbeat sender stopped")
	})
}
