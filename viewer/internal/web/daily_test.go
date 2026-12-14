// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

func TestDatabaseAgeCalendarDays(t *testing.T) {
	location := mustVienna(t)
	for _, tc := range []struct {
		name        string
		oldest, now time.Time
		limit       *int
		want        string
	}{
		{"spring 23 hours", time.Date(2026, 3, 28, 12, 0, 0, 0, location), time.Date(2026, 3, 30, 12, 0, 0, 0, location), nil, "3 days since 2026-03-28"},
		{"autumn 25 hours", time.Date(2026, 10, 24, 12, 0, 0, 0, location), time.Date(2026, 10, 26, 12, 0, 0, 0, location), nil, "3 days since 2026-10-24"},
		{"same local day", time.Date(2026, 12, 1, 23, 30, 0, 0, time.UTC), time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC), nil, "1 day since 2026-12-02"},
		{"retention", time.Date(2026, 12, 1, 12, 0, 0, 0, location), time.Date(2026, 12, 13, 12, 0, 0, 0, location), intPtr(14), "13 / 14 days since 2026-12-01"},
		{"unlimited", time.Date(2026, 12, 1, 12, 0, 0, 0, location), time.Date(2026, 12, 1, 13, 0, 0, 0, location), intPtr(0), "1 day since 2026-12-01"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := OverviewView{Overview: store.Overview{Oldest: tc.oldest}, Updated: tc.now, location: location, DBRetentionDays: tc.limit}
			if got := v.DatabaseAge(); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func intPtr(n int) *int { return &n }

func TestDailyChartRetentionMarker(t *testing.T) {
	location := mustVienna(t)
	first := time.Date(2026, 3, 28, 0, 0, 0, 0, location)
	days := []store.DayCount{{Day: first, Total: 3}, {Day: first.AddDate(0, 0, 1), Total: 4}, {Day: first.AddDate(0, 0, 2), Total: 5}}
	for _, tc := range []struct {
		name       string
		oldest     time.Time
		marker     bool
		x          float64
		countsOnly int
	}{
		{"before chart", first.Add(-time.Second), false, 0, 0},
		{"first day", first.Add(time.Hour), true, 0, 0},
		{"last day", days[2].Day.Add(time.Hour), true, 320, 2},
		{"absent", time.Time{}, false, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chart := newDailyChart(days, tc.oldest)
			if chart.HasMarker != tc.marker || chart.MarkerX != tc.x {
				t.Errorf("marker = %v at %v", chart.HasMarker, chart.MarkerX)
			}
			for i, bar := range chart.Bars {
				if bar.CountsOnly != (i < tc.countsOnly) {
					t.Errorf("bar %d counts only = %v", i, bar.CountsOnly)
				}
			}
			var b bytes.Buffer
			if err := dailyChart(chart).Render(context.Background(), &b); err != nil {
				t.Fatal(err)
			}
			if err := dailyTable(chart).Render(context.Background(), &b); err != nil {
				t.Fatal(err)
			}
			body := b.String()
			markers := 0
			if tc.marker {
				markers = 1
				assertContains(t, body, "messages kept from here", fmt.Sprintf(`x1="%.1f" x2="%.1f"`, tc.x, tc.x))
			}
			if got := strings.Count(body, `class="retention-marker"`); got != markers {
				t.Errorf("%d marker lines, want %d", got, markers)
			}
			if !strings.Contains(body, `class="retention-label"`) {
				t.Error("the label row must be rendered with and without marker")
			}
			if strings.Count(body, `counts-hint`) != tc.countsOnly {
				t.Errorf("table counts-only hints: %s", body)
			}
			if strings.Count(body, `class="day-bar counts-only"`) != tc.countsOnly {
				t.Errorf("chart counts-only bars: %s", body)
			}
		})
	}
}

func TestSettingsCacheDoesNotWaitAndExpires(t *testing.T) {
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
		fmt.Fprint(w, `{"dbRetentionDays":14,"statsRetentionDays":7}`)
	}))
	defer server.Close()
	h := &handler{Dependencies: Dependencies{Service: service.New(server.URL), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	if got := h.retentionSettings(); got.DBRetentionDays != nil {
		t.Fatal("initial request should not wait for settings")
	}
	<-started
	if got := h.retentionSettings(); got.DBRetentionDays != nil || calls.Load() != 1 {
		t.Fatal("concurrent request did not reuse pending refresh")
	}
	close(release)
	waitSettings(t, h)
	got := h.retentionSettings()
	if got.DBRetentionDays == nil || *got.DBRetentionDays != 14 || got.StatsRetentionDays == nil || *got.StatsRetentionDays != 7 {
		t.Fatalf("settings: %+v", got)
	}
	if calls.Load() != 1 {
		t.Fatal("settings were not cached")
	}
	h.settingsMu.Lock()
	h.settingsExpires = time.Now().Add(-time.Second)
	h.settingsMu.Unlock()
	if got := h.retentionSettings(); got.DBRetentionDays == nil || *got.DBRetentionDays != 14 {
		t.Fatalf("settings during refresh: %+v, want the last known ones", got)
	}
	waitSettings(t, h)
	if calls.Load() != 2 {
		t.Fatalf("requests after expiration: %d", calls.Load())
	}
}

func waitSettings(t *testing.T, h *handler) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		h.settingsMu.Lock()
		loading := h.settingsLoading
		h.settingsMu.Unlock()
		if !loading {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("settings refresh did not finish")
}

func TestSettingsTimeoutAndMissingService(t *testing.T) {
	h := &handler{}
	if got := h.retentionSettings(); got.DBRetentionDays != nil || got.StatsRetentionDays != nil {
		t.Fatalf("unconfigured settings: %+v", got)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-r.Context().Done()
	}))
	defer server.Close()
	h = &handler{Dependencies: Dependencies{Service: service.New(server.URL), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}}
	h.retentionSettings()
	waitSettings(t, h)
	if got := h.retentionSettings(); got.DBRetentionDays != nil || got.StatsRetentionDays != nil || calls.Load() != 1 {
		t.Fatalf("failed refresh should be cached without settings: %+v, %d calls", got, calls.Load())
	}
}

func TestOverviewRetentionSettings(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		status, days   int
		limit          string
	}{
		{"short history", `{"dbRetentionDays":14,"statsRetentionDays":7}`, 200, 7, " / 14 days"},
		{"one day", `{"dbRetentionDays":14,"statsRetentionDays":1}`, 200, 1, " / 14 days"},
		{"long history", `{"dbRetentionDays":14,"statsRetentionDays":400}`, 200, 31, " / 14 days"},
		{"unlimited", `{"dbRetentionDays":0,"statsRetentionDays":0}`, 200, 31, ""},
		{"database disabled", `{"dbRetentionDays":null,"statsRetentionDays":null}`, 200, 31, ""},
		{"unavailable", "", 500, 31, ""},
		{"missing fields", `{}`, 200, 31, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.response)
			}))
			defer server.Close()
			h := &handler{Dependencies: Dependencies{Service: service.New(server.URL), Store: fixtureStore(t), Location: mustVienna(t), Now: func() time.Time { return fixtureNow }, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}}
			h.retentionSettings()
			waitSettings(t, h)
			rec := httptest.NewRecorder()
			h.overview(rec, httptest.NewRequest(http.MethodGet, "/", nil))
			body := rec.Body.String()
			unit := "DAYS"
			if tc.days == 1 {
				unit = "DAY"
			}
			assertContains(t, body, fmt.Sprintf("LAST %d %s", tc.days, unit))
			if count := strings.Count(body, `data-day=`); count != tc.days {
				t.Errorf("got %d bars, want %d", count, tc.days)
			}
			if tc.limit != "" && !strings.Contains(body, tc.limit) {
				t.Errorf("missing limit %s", tc.limit)
			}
			if tc.limit == "" && strings.Contains(body, " / 14 days") {
				t.Error("unexpected limit")
			}
		})
	}
}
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
