package receiver

import (
	"context"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/message"
	"github.com/noschvie/phylax-syslog-service/internal/metrics"
)

// getTestNowOffset returns the test offset in milliseconds, if set.
// First tries to read from a .test-now-offset file, then falls back to environment variable.
func getTestNowOffset() int {
	// Try to read from file first (for dynamic test updates)
	locations := []string{
		".test-now-offset",
		"./.test-now-offset",
	}

	for _, loc := range locations {
		if data, err := os.ReadFile(loc); err == nil {
			if offsetStr := strings.TrimSpace(string(data)); offsetStr != "" {
				if offset, err := strconv.Atoi(offsetStr); err == nil {
					return offset
				}
			}
		}
	}

	// Fall back to environment variable
	if offsetStr, exists := os.LookupEnv("PHYLAX_TEST_NOW_OFFSET"); exists {
		if offset, err := strconv.Atoi(offsetStr); err == nil {
			return offset
		}
	}

	return 0
}

// Handler is called when a syslog message is received.
type Handler func(context.Context, *message.Datagram)

// Receiver listens for UDP syslog messages and routes them to a handler.
type Receiver struct {
	config  *config.Config
	logger  *logging.Logger
	socket  *net.UDPConn
	handler Handler

	once    sync.Once
	started atomic.Bool
	stopped atomic.Bool
}

// New creates a new Receiver.
func New(cfg *config.Config, logger *logging.Logger, handler Handler) *Receiver {
	return &Receiver{
		config:  cfg,
		logger:  logger,
		handler: handler,
	}
}

// Start begins listening for UDP syslog messages.
func (r *Receiver) Start(ctx context.Context) error {
	var err error
	r.once.Do(func() {
		if r.started.Load() {
			err = fmt.Errorf("receiver already started")
			return
		}

		addr := net.UDPAddr{
			Port: r.config.SyslogPort,
			IP:   net.ParseIP("0.0.0.0"),
		}

		r.socket, err = net.ListenUDP("udp4", &addr)
		if err != nil {
			err = fmt.Errorf("failed to listen on UDP 0.0.0.0:%d: %w", r.config.SyslogPort, err)
			return
		}

		// Configure receive buffer if specified
		// A failure here is only a warning, as in Node.js: the service keeps
		// running with the default buffer.
		if r.config.SyslogUDPBufferSize > 0 {
			if bufErr := r.socket.SetReadBuffer(r.config.SyslogUDPBufferSize); bufErr != nil {
				r.logger.Warn("could not set UDP receive buffer size", logging.Any("requested", r.config.SyslogUDPBufferSize), logging.Any("error", bufErr))
			} else {
				r.logger.Info("UDP receive buffer configured", logging.Any("requested", r.config.SyslogUDPBufferSize))
			}
		}

		r.logger.Info("syslog receiver listening",
			logging.Any("port", r.config.SyslogPort))

		r.started.Store(true)

		// Start receiving in a goroutine
		go r.receive(ctx)
	})

	return err
}

// receive reads UDP datagrams and processes them.
func (r *Receiver) receive(ctx context.Context) {
	defer func() {
		r.stopped.Store(true)
		r.logger.Debug("receiver stopped")
	}()

	// Largest possible UDP payload: longer messages must not be truncated
	// (RFC 5424 allows messages beyond 2048 bytes; Node.js receives them whole)
	buffer := make([]byte, 65535)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		// Set read deadline to allow context cancellation
		r.socket.SetReadDeadline(time.Now().Add(1 * time.Second))

		n, remoteAddr, err := r.socket.ReadFromUDP(buffer)
		if err != nil {
			if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
				// Timeout is expected, check context and loop
				continue
			}
			if ctx.Err() != nil {
				return
			}
			metrics.SocketErrors.Inc()
			r.logger.Error("udp read error", logging.Any("error", err))
			continue
		}

		metrics.BytesReceived.Add(float64(n))

		// Parse the received datagram
		payload := buffer[:n]
		now := time.Now()

		// Apply test offset if set (from file or env var)
		if offset := getTestNowOffset(); offset != 0 {
			now = now.Add(time.Duration(offset) * time.Millisecond)
		}

		dg := &message.Datagram{
			Payload:    append([]byte{}, payload...),
			ReceivedAt: now,
			RemoteAddr: remoteAddr.IP.String(),
			RemotePort: remoteAddr.Port,
		}

		// Call handler with the datagram
		r.handler(ctx, dg)
	}
}

// Stop closes the UDP socket and waits for the receiver to stop.
func (r *Receiver) Stop() error {
	if !r.started.Load() {
		return nil
	}

	if r.socket != nil {
		return r.socket.Close()
	}

	return nil
}

// IsRunning returns true if the receiver is actively listening.
func (r *Receiver) IsRunning() bool {
	return r.started.Load() && !r.stopped.Load()
}
