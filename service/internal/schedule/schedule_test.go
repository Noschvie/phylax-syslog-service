// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package schedule

import (
	"testing"
	"time"
)

func TestNextDaily(t *testing.T) {
	loc := time.FixedZone("CET", 3600)
	cases := []struct{ now, want time.Time }{
		{time.Date(2026, 12, 1, 0, 0, 0, 0, loc), time.Date(2026, 12, 1, 0, 30, 0, 0, loc)},
		{time.Date(2026, 12, 1, 0, 30, 0, 0, loc), time.Date(2026, 12, 2, 0, 30, 0, 0, loc)},
		{time.Date(2026, 12, 31, 13, 0, 0, 0, loc), time.Date(2027, 1, 1, 0, 30, 0, 0, loc)},
	}
	for _, c := range cases {
		if got := NextDaily(c.now, 0, 30); !got.Equal(c.want) {
			t.Errorf("NextDaily(%v) = %v, want %v", c.now, got, c.want)
		}
	}
}

func TestNextDailyAcrossDST(t *testing.T) {
	vienna, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Skip("no zoneinfo")
	}
	// The night of the switch to summer time (2027-03-28)
	now := time.Date(2027, 3, 27, 12, 0, 0, 0, vienna)
	got := NextDaily(now, 0, 45)
	if got.Day() != 28 || got.Hour() != 0 || got.Minute() != 45 {
		t.Fatalf("got %v", got)
	}
}
