// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

func TestHostTags(t *testing.T) {
	s := openFixture(t)
	tags, err := s.HostTags(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var nas []string
	for _, tag := range tags["nas"] {
		nas = append(nas, tag.Tag)
	}
	// most recently seen first
	if !slices.Equal(nas, []string{"backup", "systemd", "smartd", "cron"}) {
		t.Errorf("nas tags: %v", nas)
	}
	if got := tags["tasmota-9FBF00"]; len(got) != 1 || got[0].Tag != "tasmota" || got[0].MessageCount != 3 ||
		!got[0].FirstSeen.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) ||
		!got[0].LastSeen.Equal(time.Date(2026, 12, 1, 10, 11, 0, 0, time.UTC)) {
		t.Errorf("tasmota-9FBF00: %+v", got)
	}
	if got := tags["192.168.1.30"]; len(got) != 1 || got[0].Tag != "" || got[0].MessageCount != 1 {
		t.Errorf("host without tag: %+v", got)
	}
}

func TestMessagesTagFilter(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	ids := func(f Filter) []int64 {
		t.Helper()
		page, err := s.Messages(ctx, f, Cursor{}, 100, fixtureNow)
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, m := range page.Messages {
			ids = append(ids, m.ID)
		}
		return ids
	}
	cases := []struct {
		name   string
		filter Filter
		want   []int64
	}{
		{"host and tag", filterWith(func(f *Filter) { f.Host = "nas"; f.Tag = "cron" }), []int64{1}},
		{"tag of several hosts", filterWith(func(f *Filter) { f.Tag = "tasmota" }), []int64{14, 5, 4, 3}},
		{"no tag", filterWith(func(f *Filter) { f.Tag = NoTag }), []int64{11}},
		{"no tag of a host with tags", filterWith(func(f *Filter) { f.Host = "nas"; f.Tag = NoTag }), nil},
		{"unknown tag", filterWith(func(f *Filter) { f.Tag = "nothing" }), nil},
		// cron was last seen on 30 Nov: nothing in the last hour
		{"silent tag", filterWith(func(f *Filter) { f.Host = "nas"; f.Tag = "cron"; f.Since = time.Hour }), nil},
		{"tag within range", filterWith(func(f *Filter) { f.Host = "nas"; f.Tag = "backup"; f.Since = time.Hour }), []int64{10}},
		{"tag after the range", filterWith(func(f *Filter) {
			f.Tag = "backup"
			f.Until = time.Date(2026, 12, 1, 10, 7, 0, 0, time.UTC)
		}), nil},
	}
	for _, c := range cases {
		if got := ids(c.filter); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A tag outside the time range is answered from host_tags alone.
func TestTagOutOfRange(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	db, err := s.conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		filter Filter
		want   bool
	}{
		{"no tag filter", filterWith(func(f *Filter) { f.Since = time.Minute }), false},
		{"unknown tag", filterWith(func(f *Filter) { f.Tag = "nothing" }), true},
		{"unknown pair", filterWith(func(f *Filter) { f.Host = "router"; f.Tag = "cron" }), true},
		{"silent pair", filterWith(func(f *Filter) { f.Host = "nas"; f.Tag = "cron"; f.Since = 24 * time.Hour }), true},
		{"pair in range", filterWith(func(f *Filter) { f.Host = "nas"; f.Tag = "cron"; f.Since = 48 * time.Hour }), false},
		{"no tag", filterWith(func(f *Filter) { f.Tag = NoTag; f.Since = time.Hour }), false},
	}
	for _, c := range cases {
		if got := s.tagOutOfRange(ctx, db, c.filter, fixtureNow); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
