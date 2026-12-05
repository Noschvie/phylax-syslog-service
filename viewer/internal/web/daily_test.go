// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

func TestOverviewShowsMessagesPerDay(t *testing.T) {
	resp, body := get(t, newTestHandler(t, fixtureStore(t), nil), "/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	assertContains(t, body,
		`<div class="eyebrow">LAST 31 DAYS</div><h2 id="daily-heading">Messages per day</h2>`,
		"max 12 / day",
		// today and yesterday link to their messages, with the counts as accessible name
		`<a class="day-bar" href="/messages?range=2026-12-01" aria-label="Tue 1 Dec 2026: 12 messages, 3 errors, 1 warning (today so far)" data-day="2026-12-01">`,
		`<a class="day-bar" href="/messages?range=2026-11-30" aria-label="Mon 30 Nov 2026: 2 messages, 0 errors, 0 warnings" data-day="2026-11-30">`,
		// the fixture history starts on 30 Nov: older days are "no data", not 0
		`<g class="day-bar" role="img" aria-label="Sun 29 Nov 2026: no data (before the start of the statistics)" data-day="2026-11-29">`,
		`<g class="day-bar" role="img" aria-label="Sun 1 Nov 2026: no data (before the start of the statistics)" data-day="2026-11-01">`,
		`class="bar-errors"`, `class="bar-warnings"`, `class="bar-other"`, `class="bar-nodata"`,
		`<span class="legend-swatch nodata"></span>No data`,
		`<details class="daily-table" data-remember-open="overview-daily-table">`,
		`<a href="/messages?range=2026-12-01">Tue 1 Dec 2026</a>`,
	)
	if got := strings.Count(body, `class="day-bar"`); got != 31 {
		t.Errorf("%d day bars, want 31", got)
	}
}

func TestMessagesOfOneDay(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), nil)
	for _, tc := range []struct {
		day   string
		label string
		rows  int
	}{
		{"2026-12-01", "Tue 1 Dec 2026", 12},
		{"2026-11-30", "Mon 30 Nov 2026", 2},
		{"2026-11-29", "Sun 29 Nov 2026", 0},
	} {
		resp, body := get(t, h, "/messages?range="+tc.day)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status = %d", tc.day, resp.StatusCode)
		}
		if got := strings.Count(body, "<tr data-id="); got != tc.rows {
			t.Errorf("%s: %d rows, want %d", tc.day, got, tc.rows)
		}
		assertContains(t, body,
			`<option value="`+tc.day+`" selected>`+tc.label+`</option>`,
			tc.label+", newest first.",
		)
		if tc.rows > 0 {
			// the detail links keep the day, so Older / Newer stay within it
			assertContains(t, body, "?range="+tc.day)
		}
	}

	// not a valid day: the default range
	_, body := get(t, h, "/messages?range=2026-13-01")
	assertContains(t, body, `<option value="24h" selected>`)
	if strings.Contains(body, `value="2026-13-01"`) {
		t.Error("invalid day offered as range")
	}
}

func TestParseMessagesQueryDayUsesLocalDayBoundaries(t *testing.T) {
	vienna := mustVienna(t)
	for _, tc := range []struct {
		day         string
		from, until time.Time
	}{
		{"2026-12-04", time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC), time.Date(2026, 12, 4, 23, 0, 0, 0, time.UTC)},
		// DST changes: 23 and 25 hours
		{"2026-03-29", time.Date(2026, 3, 28, 23, 0, 0, 0, time.UTC), time.Date(2026, 3, 29, 22, 0, 0, 0, time.UTC)},
		{"2026-10-25", time.Date(2026, 10, 24, 22, 0, 0, 0, time.UTC), time.Date(2026, 10, 25, 23, 0, 0, 0, time.UTC)},
	} {
		form, filter, _ := parseMessagesQuery(url.Values{"range": {tc.day}}, vienna)
		if form.Range != tc.day || filter.Since != 0 {
			t.Errorf("%s: range %q, since %s", tc.day, form.Range, filter.Since)
		}
		if !filter.From.Equal(tc.from) || !filter.Until.Equal(tc.until) {
			t.Errorf("%s: [%s, %s), want [%s, %s)", tc.day, filter.From.UTC(), filter.Until.UTC(), tc.from, tc.until)
		}
	}
}

func TestNewDailyChart(t *testing.T) {
	vienna := mustVienna(t)
	day := func(d int) time.Time { return time.Date(2026, 12, d, 0, 0, 0, 0, vienna) }
	oldest := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC) // message retention
	chart := newDailyChart([]store.DayCount{
		{Day: day(1), NoData: true},
		{Day: day(2), Total: 4, Errors: 1, Warnings: 1}, // partly deleted: still linked
		{Day: day(3)},
		{Day: day(4), Total: 8, Errors: 2, Warnings: 2},
	}, oldest)
	if chart.Max != 8 || !chart.HasNoData || len(chart.Bars) != 4 {
		t.Fatalf("chart: max %d, no data %v, %d bars", chart.Max, chart.HasNoData, len(chart.Bars))
	}
	links := []string{"", "/messages?range=2026-12-02", "", "/messages?range=2026-12-04"}
	for i, bar := range chart.Bars {
		if bar.Link != links[i] {
			t.Errorf("bar %d: link %q, want %q", i, bar.Link, links[i])
		}
	}
	full := chart.Bars[3]
	if full.ErrorY != chartBaseline-full.ErrorHeight || full.WarningY != full.ErrorY-full.WarningHeight ||
		full.OtherY != full.WarningY-full.OtherHeight {
		t.Errorf("parts not stacked: %+v", full)
	}
	if got := full.ErrorHeight + full.WarningHeight + full.OtherHeight; got < chartBaseline-chartTop-0.01 || got > chartBaseline-chartTop+0.01 {
		t.Errorf("highest bar is %.2f high, want %.2f", got, chartBaseline-chartTop)
	}
	if full.Label == "" || chart.Bars[2].Label != "" {
		t.Errorf("axis labels: every 7th day ending with the last one")
	}

	// a day that ended before the oldest stored message shows the chart only
	chart = newDailyChart([]store.DayCount{{Day: day(1), Total: 3}}, oldest)
	if chart.Bars[0].Link != "" {
		t.Errorf("deleted day links to %q", chart.Bars[0].Link)
	}
	if rows := newDailyChart([]store.DayCount{{Day: day(1)}, {Day: day(2)}}, oldest).Rows(); !rows[0].Day.Equal(day(2)) {
		t.Error("table rows are not newest first")
	}
}
