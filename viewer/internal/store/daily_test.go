// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"testing"
	"time"
)

func vienna(t *testing.T) *time.Location {
	t.Helper()
	location, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	return location
}

// hourly returns one bucket of count messages per UTC hour in [from, to).
func hourly(from, to time.Time, count int64) []HourCount {
	var hours []HourCount
	for h := from; h.Before(to); h = h.Add(time.Hour) {
		hours = append(hours, HourCount{Start: h, Total: count})
	}
	return hours
}

func TestGroupDaysUsesLocalDaysAcrossDSTChanges(t *testing.T) {
	location := vienna(t)
	for _, tc := range []struct {
		name  string
		day   time.Time // the DST day, local midnight
		hours int64
	}{
		{"spring forward", time.Date(2026, 3, 29, 0, 0, 0, 0, location), 23},
		{"fall back", time.Date(2026, 10, 25, 0, 0, 0, 0, location), 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first := tc.day.AddDate(0, 0, -1)
			last := tc.day.AddDate(0, 0, 2)
			// one message every UTC hour from a day before to a day after the window
			hours := hourly(first.Add(-24*time.Hour).UTC(), last.Add(24*time.Hour).UTC(), 1)
			days := GroupDays(hours, first, 3, location, first.Add(-48*time.Hour))
			if len(days) != 3 {
				t.Fatalf("days: %d", len(days))
			}
			want := []int64{24, tc.hours, 24}
			for i, d := range days {
				if d.Total != want[i] || d.NoData {
					t.Errorf("day %d (%s): total %d, no data %v; want %d", i, d.Day, d.Total, d.NoData, want[i])
				}
				if d.Day.Hour() != 0 || d.Day.Location() != location {
					t.Errorf("day %d starts at %s", i, d.Day)
				}
				if got := d.End().Sub(d.Day); got != time.Duration(want[i])*time.Hour {
					t.Errorf("day %d lasts %s", i, got)
				}
			}
			if !days[1].Day.Equal(tc.day) {
				t.Errorf("DST day is %s, want %s", days[1].Day, tc.day)
			}
		})
	}
}

func TestGroupDaysEmptyDaysAndHistoryStart(t *testing.T) {
	location := vienna(t)
	first := time.Date(2026, 11, 1, 0, 0, 0, 0, location)
	// the history starts in the afternoon of the third day (UTC 14:00 = 15:00 CET)
	historyStart := time.Date(2026, 11, 3, 14, 0, 0, 0, time.UTC)
	hours := []HourCount{
		{Start: historyStart, Total: 5, Errors: 2, Warnings: 1},
		// 23:00 UTC on 4 Nov is 00:00 on 5 Nov in Vienna
		{Start: time.Date(2026, 11, 4, 23, 0, 0, 0, time.UTC), Total: 7, Warnings: 7},
		// before the first day: ignored
		{Start: time.Date(2026, 10, 31, 22, 0, 0, 0, time.UTC), Total: 9},
	}
	days := GroupDays(hours, first, 6, location, historyStart)
	want := []DayCount{
		{NoData: true}, {NoData: true},
		{Total: 5, Errors: 2, Warnings: 1},
		{}, // within the history, no messages: 0
		{Total: 7, Warnings: 7},
		{},
	}
	for i, d := range days {
		w := want[i]
		if d.Total != w.Total || d.Errors != w.Errors || d.Warnings != w.Warnings || d.NoData != w.NoData {
			t.Errorf("%s: %+v, want %+v", d.Day.Format(time.DateOnly), d, w)
		}
	}

	for _, d := range GroupDays(nil, first, 3, location, time.Time{}) {
		if !d.NoData {
			t.Errorf("without history %s should be no data", d.Day.Format(time.DateOnly))
		}
	}
}

func TestDailyCounts(t *testing.T) {
	location := vienna(t)
	days, err := openFixture(t).DailyCounts(context.Background(), fixtureNow, location, 31)
	if err != nil {
		t.Fatal(err)
	}
	if len(days) != 31 {
		t.Fatalf("days: %d", len(days))
	}
	today, yesterday := days[30], days[29]
	if !today.Day.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, location)) {
		t.Errorf("last day %s", today.Day)
	}
	if today.Total != 12 || today.Errors != 3 || today.Warnings != 1 || today.NoData {
		t.Errorf("today: %+v", today)
	}
	if yesterday.Total != 2 || yesterday.Errors != 0 || yesterday.NoData {
		t.Errorf("yesterday: %+v", yesterday)
	}
	// the fixture history starts on 30 Nov
	for _, d := range days[:29] {
		if !d.NoData || d.Total != 0 {
			t.Errorf("%s: %+v, want no data", d.Day.Format(time.DateOnly), d)
		}
	}
}

func TestMessagesBetween(t *testing.T) {
	s := openFixture(t)
	filter := NoFilter()
	filter.From = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	filter.Until = time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	page, err := s.Messages(context.Background(), filter, Cursor{}, 100, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 12 {
		t.Errorf("1 Dec: %d messages", len(page.Messages))
	}
	filter.From, filter.Until = filter.From.AddDate(0, 0, -1), filter.From
	page, err = s.Messages(context.Background(), filter, Cursor{}, 100, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 2 {
		t.Errorf("30 Nov: %d messages", len(page.Messages))
	}
}
