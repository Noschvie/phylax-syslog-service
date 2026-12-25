// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package mqtt is the read-only broker connection of the viewer (paho
// autopaho, MQTT 5), reduced from the client of uptime-kuma-topstatus: one
// subscription, no publishing, no last will. The connection is established
// and kept in the background, so the viewer works without a broker.
package mqtt

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"sync"
	"time"

	"github.com/eclipse/paho.golang/autopaho"
	"github.com/eclipse/paho.golang/paho"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/config"
)

const (
	keepAlive        = 60 // seconds
	connectTimeout   = 30 * time.Second
	subscribeTimeout = 10 * time.Second
	stopTimeout      = 2 * time.Second
)

// retryDelay is the pause between connect attempts (a variable for the tests).
var retryDelay = 5 * time.Second

// Handler receives the messages of the subscription, one after the other.
type Handler func(topic string, payload []byte)

// Phase is the state of the connection.
type Phase int

const (
	Connecting Phase = iota // first attempt, no result yet
	Connected
	Disconnected // lost or never established; retried in the background
)

// State is a snapshot of the connection for the service page.
type State struct {
	Phase  Phase
	Broker string    // address without credentials
	Since  time.Time // start of the phase
	// Error is why the broker is not connected.
	Error string
	// SubscribeError is why the subscription of this connection failed.
	SubscribeError string
}

// Client is the connection to one broker.
type Client struct {
	cfg    config.MQTTConfig
	logger *slog.Logger

	mu    sync.Mutex
	state State
}

// New returns a client that does nothing until Run.
func New(cfg config.MQTTConfig, logger *slog.Logger) *Client {
	return &Client{cfg: cfg, logger: logger, state: State{Broker: cfg.Broker.String(), Since: time.Now()}}
}

// State returns the current state; safe for concurrent use.
func (c *Client) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// setPhase changes the phase. Since keeps the start of an outage through all
// failed attempts, and a connection loss without a reason keeps the one the
// broker gave before.
func (c *Client) setPhase(phase Phase, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Phase != phase {
		c.state.Phase, c.state.Since = phase, time.Now()
	}
	if reason != "" || phase == Connected {
		c.state.Error = reason
	}
	c.state.SubscribeError = ""
}

func (c *Client) setError(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.Error = reason
}

// setSubscribeError records a failed subscription of the connection that
// started at since; the late error of an earlier connection is ignored.
func (c *Client) setSubscribeError(since time.Time, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Phase == Connected && c.state.Since.Equal(since) {
		c.state.SubscribeError = reason
	}
}

// Run subscribes to filter and passes the messages to handler until ctx
// ends. It reconnects and subscribes again after a connection loss.
func (c *Client) Run(ctx context.Context, filter string, handler Handler) error {
	cfg, logger, broker := c.cfg, c.logger, c.cfg.Broker.String()
	// The connection outlives ctx for a clean disconnect.
	connCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	defer cancel()

	failing := false // log an outage once, not every retry
	client := autopaho.ClientConfig{
		ServerUrls:                    []*url.URL{cfg.Broker},
		KeepAlive:                     keepAlive,
		CleanStartOnInitialConnection: true,
		ConnectTimeout:                connectTimeout,
		ReconnectBackoff:              autopaho.NewConstantBackoff(retryDelay),
		ConnectUsername:               cfg.Username,
		OnConnectionUp: func(cm *autopaho.ConnectionManager, _ *paho.Connack) {
			failing = false
			c.setPhase(Connected, "")
			logger.Info("MQTT connected", "broker", broker)
			go c.subscribe(connCtx, cm, filter, c.State().Since)
		},
		OnConnectionDown: func() bool {
			c.setPhase(Disconnected, "")
			logger.Warn("MQTT connection lost, reconnecting", "broker", broker)
			return true
		},
		OnConnectError: func(err error) {
			c.setPhase(Disconnected, err.Error())
			if !failing {
				logger.Warn("MQTT connect failed, retrying in the background", "broker", broker, "error", err.Error())
			}
			failing = true
		},
		ClientConfig: paho.ClientConfig{
			ClientID: cfg.ClientID,
			OnPublishReceived: []func(paho.PublishReceived) (bool, error){
				func(pr paho.PublishReceived) (bool, error) {
					handler(pr.Packet.Topic, pr.Packet.Payload)
					return true, nil
				},
			},
			OnServerDisconnect: func(d *paho.Disconnect) {
				c.setError(fmt.Sprintf("closed by the broker (reason code %d)", d.ReasonCode))
				logger.Warn("MQTT broker closed the connection", "broker", broker, "reasonCode", d.ReasonCode)
			},
		},
	}
	if cfg.Password != "" {
		client.ConnectPassword = []byte(cfg.Password)
	}

	cm, err := autopaho.NewConnection(connCtx, client)
	if err != nil {
		c.setPhase(Disconnected, err.Error())
		return err
	}
	<-ctx.Done()
	stopCtx, stop := context.WithTimeout(connCtx, stopTimeout)
	defer stop()
	_ = cm.Disconnect(stopCtx) // not connected: nothing to close
	return nil
}

func (c *Client) subscribe(ctx context.Context, cm *autopaho.ConnectionManager, filter string, since time.Time) {
	ctx, cancel := context.WithTimeout(ctx, subscribeTimeout)
	defer cancel()
	if _, err := cm.Subscribe(ctx, &paho.Subscribe{
		Subscriptions: []paho.SubscribeOptions{{Topic: filter}},
	}); err != nil && ctx.Err() != context.Canceled {
		c.setSubscribeError(since, err.Error())
		c.logger.Error("MQTT subscribe failed", "filter", filter, "error", err.Error())
	}
}
