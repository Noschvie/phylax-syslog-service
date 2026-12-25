// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package mqtt is the read-only broker connection of the viewer (paho
// autopaho, MQTT 5), reduced from the client of uptime-kuma-topstatus: one
// subscription, no publishing, no last will. The connection is established
// and kept in the background, so the viewer works without a broker.
package mqtt

import (
	"context"
	"log/slog"
	"net/url"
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

// Run subscribes to filter and passes the messages to handler until ctx
// ends. It reconnects and subscribes again after a connection loss.
func Run(ctx context.Context, cfg config.MQTTConfig, filter string, handler Handler, logger *slog.Logger) error {
	broker := cfg.Broker.String()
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
			logger.Info("MQTT connected", "broker", broker)
			go subscribe(connCtx, cm, filter, logger)
		},
		OnConnectionDown: func() bool {
			logger.Warn("MQTT connection lost, reconnecting", "broker", broker)
			return true
		},
		OnConnectError: func(err error) {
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
				logger.Warn("MQTT broker closed the connection", "broker", broker, "reasonCode", d.ReasonCode)
			},
		},
	}
	if cfg.Password != "" {
		client.ConnectPassword = []byte(cfg.Password)
	}

	cm, err := autopaho.NewConnection(connCtx, client)
	if err != nil {
		return err
	}
	<-ctx.Done()
	stopCtx, stop := context.WithTimeout(connCtx, stopTimeout)
	defer stop()
	_ = cm.Disconnect(stopCtx) // not connected: nothing to close
	return nil
}

func subscribe(ctx context.Context, cm *autopaho.ConnectionManager, filter string, logger *slog.Logger) {
	ctx, cancel := context.WithTimeout(ctx, subscribeTimeout)
	defer cancel()
	if _, err := cm.Subscribe(ctx, &paho.Subscribe{
		Subscriptions: []paho.SubscribeOptions{{Topic: filter}},
	}); err != nil && ctx.Err() != context.Canceled {
		logger.Error("MQTT subscribe failed", "filter", filter, "error", err.Error())
	}
}
