// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

func ids(messages []Message) []int64 {
	var result []int64
	for _, m := range messages {
		result = append(result, m.ID)
	}
	return result
}

func TestMessageByID(t *testing.T) {
	s := openFixture(t)
	m, err := s.Message(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if m.Hostname != "nas" || m.Text != "Backup finished\nfiles: 1234\nsize: 5 GB" {
		t.Errorf("message 10 = %+v", m)
	}
	if _, err := s.Message(context.Background(), 999); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing message: err = %v", err)
	}
}

func TestMessageContext(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	m, err := s.Message(ctx, 8) // nas: 1, 8, 9, 10
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.MessageContext(ctx, m, 25)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(c.Before); !slices.Equal(got, []int64{1}) {
		t.Errorf("before = %v", got)
	}
	if got := ids(c.After); !slices.Equal(got, []int64{9, 10}) {
		t.Errorf("after = %v", got)
	}

	c, err = s.MessageContext(ctx, m, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids(c.Before), []int64{1}) || !slices.Equal(ids(c.After), []int64{9}) {
		t.Errorf("limit 1: before %v after %v", ids(c.Before), ids(c.After))
	}
}

func TestSimilarCount(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		host, tag string
		since     time.Time
		want      int64
	}{
		{"tasmota-9FBF00", "tasmota", day, 3},
		{"nas", "systemd", day, 1},
		{"nas", "", day, 4},                                           // no tag: all messages of the host
		{"nas", "", time.Date(2026, 12, 1, 10, 5, 0, 0, time.UTC), 3}, // since is inclusive
		{"nas", "tasmota", day, 0},
	}
	for _, tc := range cases {
		got, err := s.SimilarCount(ctx, tc.host, tc.tag, tc.since)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Errorf("SimilarCount(%s, %q, %s) = %d, want %d", tc.host, tc.tag, tc.since, got, tc.want)
		}
	}
}

func TestHosts(t *testing.T) {
	hosts, err := openFixture(t).Hosts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, h := range hosts {
		names = append(names, h.Hostname)
	}
	want := []string{"tasmota-9FBF00", "router", "kitchen-display", "192.168.1.30", "nas", "tasmota-A1B2C3"}
	if !slices.Equal(names, want) {
		t.Errorf("hosts = %v, want most recently seen first %v", names, want)
	}
	router := hosts[1]
	if router.Sender != "192.168.1.5" || router.MessageCount != 4 || router.LastSeverity != 3 ||
		!router.FirstSeen.Before(router.LastSeen) {
		t.Errorf("router = %+v", router)
	}
}

func TestLatestIDAndMessagesAfter(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	latest, err := s.LatestID(ctx)
	if err != nil || latest != 14 {
		t.Fatalf("latest = %d, %v", latest, err)
	}
	messages, err := s.MessagesAfter(ctx, 11, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(messages); !slices.Equal(got, []int64{12, 13}) {
		t.Errorf("after 11, limit 2 = %v", got)
	}
	if messages, _ := s.MessagesAfter(ctx, latest, 10); len(messages) != 0 {
		t.Errorf("after latest = %v", ids(messages))
	}
}
