// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package live distributes new messages to the browsers of the live view.
//
// One poller per viewer process reads "WHERE id > last" from the database and
// hands every batch to all subscriptions, so the number of database queries
// does not depend on the number of browsers (viewer design, section 5.4).
package live

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

// Source is the part of the store the broker needs.
type Source interface {
	LatestID(ctx context.Context) (int64, error)
	MessagesAfter(ctx context.Context, id int64, limit int) ([]store.Message, error)
}

const (
	// batchSize is the number of rows read per query.
	batchSize = 500
	// maxBatchesPerPoll bounds the work of one poll after a burst.
	maxBatchesPerPoll = 20
	// subscriptionBuffer is the number of batches a slow browser may lag behind
	// before its subscription is closed (the browser then reconnects and
	// catches up from its last event id).
	subscriptionBuffer = 64
	// MaxSubscriptions limits concurrent live views.
	MaxSubscriptions = 100
)

// ErrTooManySubscriptions is returned when MaxSubscriptions are active.
var ErrTooManySubscriptions = errors.New("too many live views open")

// ErrClosed is returned after the broker was stopped.
var ErrClosed = errors.New("live view is shutting down")

// Subscription receives batches of new messages, oldest first. C is closed
// when the broker stops or the subscriber falls too far behind.
type Subscription struct {
	C  <-chan []store.Message
	ch chan []store.Message
}

// Broker polls the database and fans out new messages.
type Broker struct {
	source   Source
	interval time.Duration
	logger   *slog.Logger

	mu     sync.Mutex
	subs   map[*Subscription]struct{}
	closed bool
}

// NewBroker returns a broker; call Run to start polling.
func NewBroker(source Source, interval time.Duration, logger *slog.Logger) *Broker {
	if logger == nil {
		logger = slog.Default()
	}
	return &Broker{source: source, interval: interval, logger: logger, subs: map[*Subscription]struct{}{}}
}

// Subscribe registers a new receiver. Messages stored after the call are
// delivered (possibly together with a few older ones; receivers skip ids they
// already have).
func (b *Broker) Subscribe() (*Subscription, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil, ErrClosed
	}
	if len(b.subs) >= MaxSubscriptions {
		return nil, ErrTooManySubscriptions
	}
	ch := make(chan []store.Message, subscriptionBuffer)
	sub := &Subscription{C: ch, ch: ch}
	b.subs[sub] = struct{}{}
	return sub, nil
}

// Unsubscribe removes a receiver; calling it twice is harmless.
func (b *Broker) Unsubscribe(sub *Subscription) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, ok := b.subs[sub]; ok {
		delete(b.subs, sub)
		close(sub.ch)
	}
}

// Subscribers returns the number of active subscriptions.
func (b *Broker) Subscribers() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.subs)
}

// Run polls until ctx is done, then closes all subscriptions.
//
// Without subscribers it only follows the newest id (an index lookup), so a
// new subscriber never receives a backlog and never misses a message that was
// stored after it subscribed.
func (b *Broker) Run(ctx context.Context) {
	defer b.stop()
	ticker := time.NewTicker(b.interval)
	defer ticker.Stop()

	last := int64(-1) // unknown until the first successful query
	failing := false
	for {
		var err error
		last, err = b.poll(ctx, last)
		switch {
		case err != nil && ctx.Err() == nil && !failing:
			// Logged once per outage; the database may not exist yet.
			b.logger.Warn("live view cannot read the message database", "error", err)
			failing = true
		case err == nil && failing:
			b.logger.Info("live view reads the message database again")
			failing = false
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (b *Broker) poll(ctx context.Context, last int64) (int64, error) {
	if last < 0 || b.Subscribers() == 0 {
		latest, err := b.source.LatestID(ctx)
		if err != nil {
			return last, err // keep the position, never fall back to 0
		}
		return latest, nil
	}
	for range maxBatchesPerPoll {
		messages, err := b.source.MessagesAfter(ctx, last, batchSize)
		if err != nil {
			return last, err
		}
		if len(messages) == 0 {
			return last, nil
		}
		b.publish(messages)
		last = messages[len(messages)-1].ID
		if len(messages) < batchSize {
			return last, nil
		}
	}
	return last, nil
}

func (b *Broker) publish(messages []store.Message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for sub := range b.subs {
		select {
		case sub.ch <- messages:
		default:
			// The browser does not keep up: drop it, it reconnects and
			// catches up from its last event id.
			delete(b.subs, sub)
			close(sub.ch)
		}
	}
}

func (b *Broker) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	for sub := range b.subs {
		delete(b.subs, sub)
		close(sub.ch)
	}
}
