// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

// fakeSource is an in-memory message table.
type fakeSource struct {
	mu       sync.Mutex
	messages []store.Message
	err      error
	queries  int
}

func (f *fakeSource) add(texts ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, text := range texts {
		f.messages = append(f.messages, store.Message{ID: int64(len(f.messages) + 1), Text: text, Hostname: "h", Severity: 6})
	}
}

func (f *fakeSource) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeSource) LatestID(context.Context) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries++
	if f.err != nil {
		return 0, f.err
	}
	return int64(len(f.messages)), nil
}

func (f *fakeSource) MessagesAfter(_ context.Context, id int64, limit int) ([]store.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries++
	if f.err != nil {
		return nil, f.err
	}
	var result []store.Message
	for _, m := range f.messages {
		if m.ID > id && len(result) < limit {
			result = append(result, m)
		}
	}
	return result, nil
}

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func startBroker(t *testing.T, source Source) *Broker {
	t.Helper()
	b := NewBroker(source, 5*time.Millisecond, quietLogger())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { b.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return b
}

// receive collects messages until want ids arrived or the timeout expires.
func receive(t *testing.T, sub *Subscription, want int) []int64 {
	t.Helper()
	var ids []int64
	timeout := time.After(2 * time.Second)
	for len(ids) < want {
		select {
		case batch, ok := <-sub.C:
			if !ok {
				t.Fatalf("subscription closed after %v", ids)
			}
			for _, m := range batch {
				ids = append(ids, m.ID)
			}
		case <-timeout:
			t.Fatalf("received %v, want %d messages", ids, want)
		}
	}
	return ids
}

func TestBrokerDeliversOnlyNewMessagesToAllSubscribers(t *testing.T) {
	source := &fakeSource{}
	source.add("old 1", "old 2")
	b := startBroker(t, source)
	time.Sleep(20 * time.Millisecond) // the broker learns the newest id

	first, err := b.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.Subscribe()
	if err != nil {
		t.Fatal(err)
	}
	source.add("new 3", "new 4")

	for _, sub := range []*Subscription{first, second} {
		ids := receive(t, sub, 2)
		if ids[0] != 3 || ids[1] != 4 {
			t.Errorf("ids = %v, want [3 4] (no backlog)", ids)
		}
	}
}

func TestBrokerQueriesIndependentOfSubscriberCount(t *testing.T) {
	source := &fakeSource{}
	b := startBroker(t, source)
	for range 20 {
		if _, err := b.Subscribe(); err != nil {
			t.Fatal(err)
		}
	}
	source.mu.Lock()
	before := source.queries
	source.mu.Unlock()
	time.Sleep(50 * time.Millisecond) // about 10 polls
	source.mu.Lock()
	queries := source.queries - before
	source.mu.Unlock()
	if queries > 15 {
		t.Errorf("%d queries in 50 ms with 20 subscribers: one query per poll expected", queries)
	}
}

func TestBrokerSurvivesDatabaseErrors(t *testing.T) {
	source := &fakeSource{}
	source.add("a", "b", "c")
	b := startBroker(t, source)
	time.Sleep(20 * time.Millisecond)
	sub, _ := b.Subscribe()

	source.setErr(errors.New("database is locked"))
	time.Sleep(20 * time.Millisecond)
	source.setErr(nil)
	source.add("d")

	if ids := receive(t, sub, 1); ids[0] != 4 {
		t.Errorf("after an error the broker delivered %v, want [4] (no replay from 0)", ids)
	}
}

func TestBrokerStartsWithoutDatabase(t *testing.T) {
	source := &fakeSource{err: errors.New("no such file")}
	b := startBroker(t, source)
	sub, _ := b.Subscribe()
	time.Sleep(20 * time.Millisecond)
	source.mu.Lock()
	source.err = nil
	source.mu.Unlock()
	time.Sleep(20 * time.Millisecond) // learns id 0
	source.add("first")
	if ids := receive(t, sub, 1); ids[0] != 1 {
		t.Errorf("ids = %v", ids)
	}
}

func TestBrokerDropsSlowSubscriber(t *testing.T) {
	source := &fakeSource{}
	b := startBroker(t, source)
	time.Sleep(20 * time.Millisecond)
	slow, _ := b.Subscribe()
	for range subscriptionBuffer + 5 {
		source.add("x")
		time.Sleep(6 * time.Millisecond)
	}
	timeout := time.After(2 * time.Second)
	for {
		select {
		case _, ok := <-slow.C:
			if !ok {
				if b.Subscribers() != 0 {
					t.Errorf("subscribers = %d", b.Subscribers())
				}
				b.Unsubscribe(slow) // harmless after the broker closed it
				return
			}
		case <-timeout:
			t.Fatal("slow subscriber was not dropped")
		}
	}
}

func TestBrokerLimitsAndShutdown(t *testing.T) {
	b := NewBroker(&fakeSource{}, time.Hour, quietLogger())
	var subs []*Subscription
	for range MaxSubscriptions {
		sub, err := b.Subscribe()
		if err != nil {
			t.Fatal(err)
		}
		subs = append(subs, sub)
	}
	if _, err := b.Subscribe(); !errors.Is(err, ErrTooManySubscriptions) {
		t.Errorf("err = %v", err)
	}
	b.Unsubscribe(subs[0])
	b.Unsubscribe(subs[0])

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b.Run(ctx)
	if _, ok := <-subs[1].C; ok {
		t.Error("subscription still open after shutdown")
	}
	if _, err := b.Subscribe(); !errors.Is(err, ErrClosed) {
		t.Errorf("subscribe after shutdown: err = %v", err)
	}
}

func TestFilter(t *testing.T) {
	m := store.Message{Hostname: "router", Severity: 3, Tag: "kernel", Text: "Link DOWN on eth0"}
	cases := []struct {
		filter Filter
		want   bool
	}{
		{NewFilter("", -1, ""), true},
		{NewFilter("router", -1, ""), true},
		{NewFilter("nas", -1, ""), false},
		{NewFilter("", 3, ""), true},
		{NewFilter("", 2, ""), false},
		{NewFilter("", -1, "link down"), true},
		{NewFilter("", -1, "eth"), true},
		{NewFilter("", -1, "kern rout"), true}, // tag and hostname are searched too
		{NewFilter("", -1, "link up"), false},
		{NewFilter("router", 3, "down"), true},
	}
	for _, tc := range cases {
		if got := tc.filter.Match(m); got != tc.want {
			t.Errorf("%+v.Match = %v, want %v", tc.filter, got, tc.want)
		}
	}
	unknown := store.Message{Severity: -1}
	if NewFilter("", 7, "").Match(unknown) {
		t.Error("message without severity passes a severity filter")
	}
}
