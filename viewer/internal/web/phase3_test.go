// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/live"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

func TestDetailPage(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))

	resp, body := get(t, h, "/messages/10") // nas, multi-line, RFC 3164
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	assertContains(t, body,
		"<title>Message #10",
		"Backup finished\nfiles: 1234\nsize: 5 GB", // line breaks kept in <pre>
		"3 lines",
		"Phylax ISO",
		"192.168.1.10",
		`<dt>Host</dt><dd><a href="/messages?host=nas&amp;range=15m">nas</a></dd>`,
		`<a href="/messages?host=nas&amp;range=all">All messages of nas</a>`,
		`<td class="col-host"><a href="/messages?host=nas&amp;range=15m"`,
		// context: nas messages 1, 8, 9 before, current 10 highlighted
		`data-id="1"`, `data-id="9"`, `<tr data-id="10" data-href="/messages/10" class="current">`,
		`href="/live?host=nas"`,
	)
	if strings.Contains(body, `data-id="7"`) {
		t.Error("context contains a message of another host")
	}

	_, body = get(t, h, "/messages/6") // RFC 5424 with structured data
	assertContains(t, body, "Structured data", "exampleSDID@32473", "RFC 5424")

	for _, target := range []string{"/messages/999", "/messages/abc", "/messages/-1"} {
		resp, body := get(t, h, target)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status = %d", target, resp.StatusCode)
		}
		assertContains(t, body, "Not found")
	}
}

func TestDelayAndDurations(t *testing.T) {
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		received, timestamp time.Time
		want                string
	}{
		{base, base, "same time"},
		{base.Add(250 * time.Millisecond), base, "received 250 ms after the message time"},
		{base.Add(1250 * time.Millisecond), base, "received 1.25 s after the message time"},
		{base.Add(3*time.Minute + 4*time.Second), base, "received 3 min 4 s after the message time"},
		{base, base.Add(2 * time.Second), "message time 2 s after reception (sender clock ahead)"},
	}
	for _, tc := range cases {
		view := DetailView{Message: store.Message{ReceivedAt: tc.received, Timestamp: tc.timestamp}}
		if got := view.Delay(); got != tc.want {
			t.Errorf("Delay = %q, want %q", got, tc.want)
		}
	}
	if got := formatAgo(3 * 24 * time.Hour); got != "3 days ago" {
		t.Errorf("formatAgo = %q", got)
	}
}

func TestHostsPage(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	resp, body := get(t, h, "/hosts")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	// fixtureNow 10:30 UTC, quiet after 30 min: every host sent on 1 Dec
	// between 10:02 and 10:11 UTC.
	assertContains(t, body,
		"6 hosts, all sent a message within 30 min.",
		`href="/messages?host=tasmota-9FBF00&amp;range=15m"`,
		"192.168.1.22",
		"Active",
		// sortable columns (#134): the server order is marked, cells carry raw sort keys
		`<table class="message-table host-table" data-sortable data-sort-groups>`,
		// one tbody per host, so that sorting keeps a host's tag rows with it (#183)
		`<tbody class="host-group" data-hostname="nas">`,
		`<th data-sort-type="number" data-sort-first="descending" aria-sort="descending"><button type="button" class="sort-btn">LAST SEEN`,
		`<th class="num" data-sort-type="number" data-sort-first="descending"><button type="button" class="sort-btn">MESSAGES</button></th>`,
		`<td class="num" data-sort="`,
	)
	if strings.Count(body, `class="sort-btn"`) != 7 {
		t.Errorf("sort buttons = %d, want 7 (no Device column, no Actions)", strings.Count(body, `class="sort-btn"`))
	}
}

func TestHostsLinkOpensRecentMessages(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))

	_, body := get(t, h, "/messages?host=nas&range=15m")
	assertContains(t, body,
		`<option value="15m" selected>Last 15 minutes</option>`,
		`<option value="nas" selected>nas</option>`,
		"Last 15 minutes from nas",
	)
	if strings.Contains(body, "Backup finished") {
		t.Error("15-minute range includes an older message")
	}

	_, body = get(t, h, "/messages?host=nas&range=all")
	assertContains(t, body, `<option value="all" selected>All</option>`, "Backup finished")
	_, body = get(t, h, "/messages?host=nas")
	assertContains(t, body, `<option value="24h" selected>Last 24 hours</option>`, "Backup finished")
}

func TestHostSortKeys(t *testing.T) {
	when := time.Date(2026, 12, 1, 10, 0, 0, 500_000_000, time.UTC)
	if got := sortMillis(when); got != "1796119200500" {
		t.Errorf("sortMillis = %q", got)
	}
	if got := sortCount(12480); got != "12480" {
		t.Errorf("sortCount = %q", got)
	}
	if got := sortSeverity(3); got != "3" {
		t.Errorf("sortSeverity(3) = %q", got)
	}
	if got := sortSeverity(-1); got != "" {
		t.Errorf("sortSeverity(-1) = %q, want empty (unknown sorts last)", got)
	}
}

func TestHostsPageMarksQuietHosts(t *testing.T) {
	view := newHostsView([]store.Host{
		{Hostname: "busy", LastSeen: fixtureNow.Add(-time.Minute)},
		{Hostname: "silent", LastSeen: fixtureNow.Add(-48 * time.Hour)},
	}, fixtureNow, 24*time.Hour, time.UTC)
	if view.Hosts[0].Quiet || !view.Hosts[1].Quiet {
		t.Errorf("quiet = %v, %v", view.Hosts[0].Quiet, view.Hosts[1].Quiet)
	}
	if got := view.Subtitle(); got != "2 hosts, 1 quiet for more than 24 h." {
		t.Errorf("subtitle = %q", got)
	}
	if view.Hosts[1].Ago != "2 days ago" {
		t.Errorf("ago = %q", view.Hosts[1].Ago)
	}
}

func TestLivePage(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	_, body := get(t, h, "/live?host=router&sev=3&q=panic&sev=x")
	assertContains(t, body,
		`data-live-stream="/live/stream?host=router&amp;q=panic&amp;sev=3"`,
		`data-live-max="100"`,
		`<option value="router" selected>`,
		"New messages as they arrive from router",
	)
}

// R-8: the pause control stands before the state, the held count after it
// and outside the live region; the row count is the last item of the bar.
func TestLiveBarOrder(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	_, body := get(t, h, "/live")
	start := strings.Index(body, `<div class="pager live-bar">`)
	if start < 0 {
		t.Fatal("no live bar")
	}
	bar := body[start:]
	bar = bar[:strings.Index(bar, `<div class="table-scroll">`)]
	order := []string{
		`<span class="live-state">`,
		`data-live-pause aria-pressed="false"`,
		`<span data-live-pause-label>Pause</span>`,
		`data-live-status aria-live="polite"`,
		`<span class="live-pending" data-live-pending hidden></span>`,
		`data-live-reconnect hidden>Reconnect</button>`,
		`<span class="live-count" data-live-count></span>`,
	}
	last := -1
	for _, part := range order {
		i := strings.Index(bar, part)
		if i <= last {
			t.Fatalf("%q missing or out of order in the live bar:\n%s", part, bar)
		}
		last = i
	}
	status := bar[strings.Index(bar, `data-live-status`):]
	if live := status[:strings.Index(status, "</span></span>")]; strings.Contains(live, "data-live-pending") {
		t.Error("the held count is inside the live region")
	}
}

// sseEvent is one parsed server-sent event.
type sseEvent struct {
	id   string
	data string
}

// eventReader parses the event stream in the background; one reader per response.
func eventReader(body io.Reader) <-chan sseEvent {
	events := make(chan sseEvent, 100)
	go func() {
		defer close(events)
		scanner := bufio.NewScanner(body)
		scanner.Buffer(make([]byte, 64*1024), 1024*1024)
		var current sseEvent
		var data []string
		for scanner.Scan() {
			line := scanner.Text()
			switch {
			case line == "":
				if current.id != "" {
					current.data = strings.Join(data, "\n")
					events <- current
				}
				current, data = sseEvent{}, nil
			case strings.HasPrefix(line, "id: "):
				current.id = strings.TrimPrefix(line, "id: ")
			case strings.HasPrefix(line, "data: "):
				data = append(data, strings.TrimPrefix(line, "data: "))
			}
		}
	}()
	return events
}

// collect waits for n events or the deadline.
func collect(events <-chan sseEvent, n int, deadline time.Duration) []sseEvent {
	var result []sseEvent
	timeout := time.After(deadline)
	for len(result) < n {
		select {
		case event, ok := <-events:
			if !ok {
				return result
			}
			result = append(result, event)
		case <-timeout:
			return result
		}
	}
	return result
}

func startLiveServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	path := fixtureCopy(t)
	s := store.New(path)
	t.Cleanup(func() { s.Close() })
	broker := live.NewBroker(s, 10*time.Millisecond, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { broker.Run(ctx); close(done) }()
	server := httptest.NewServer(newTestHandlerWith(t, s, service.New(""), broker))
	t.Cleanup(func() {
		cancel() // ends the streams, so Close does not wait for them
		<-done
		server.Close()
	})
	return server, path
}

func openStream(t *testing.T, url, lastEventID string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("status %d, content type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	return resp
}

// insertMessage writes a message like the service does (the FTS trigger fires).
func insertMessage(t *testing.T, path, host string, severity int, text string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UnixMilli()
	if _, err := db.Exec(`INSERT INTO messages (received_at, timestamp, sender, hostname, facility, severity, tag, message, format)
		VALUES (?, ?, '192.168.1.99', ?, 1, ?, 'test', ?, 'rfc3164')`, now, now, host, severity, text); err != nil {
		t.Fatal(err)
	}
}

func TestLiveStreamBacklogAndNewMessages(t *testing.T) {
	server, path := startLiveServer(t)
	events := eventReader(openStream(t, server.URL+"/live/stream?host=router", "").Body)

	// Backlog: the 4 router messages of the fixture, oldest first.
	backlog := collect(events, 4, 2*time.Second)
	var ids []string
	for _, e := range backlog {
		ids = append(ids, e.id)
	}
	if strings.Join(ids, ",") != "2,6,7,13" {
		t.Fatalf("backlog ids = %v", ids)
	}
	if !strings.HasPrefix(backlog[0].data, `<tr data-id="2"`) {
		t.Errorf("event data is not a table row: %.80s", backlog[0].data)
	}
	assertContains(t, backlog[0].data, `href="/messages?host=router&amp;range=15m"`)

	insertMessage(t, path, "nas", 6, "not for this stream")
	insertMessage(t, path, "router", 3, "line one\nline two <b>escaped</b>")
	received := collect(events, 2, time.Second) // waits the full second: only one may arrive
	if len(received) != 1 || received[0].id != "16" {
		t.Fatalf("live events = %+v", received)
	}
	if !strings.Contains(received[0].data, "line one\nline two &lt;b&gt;escaped&lt;/b&gt;") {
		t.Errorf("multi-line message not transported or not escaped: %s", received[0].data)
	}
	assertContains(t, received[0].data, `href="/messages?host=router&amp;range=15m"`)
}

func TestLiveStreamResumesFromLastEventID(t *testing.T) {
	server, path := startLiveServer(t)
	insertMessage(t, path, "router", 3, "missed while offline")
	events := collect(eventReader(openStream(t, server.URL+"/live/stream?sev=3", "13").Body), 1, 2*time.Second)
	if len(events) != 1 || events[0].id != "15" || !strings.Contains(events[0].data, "missed while offline") {
		t.Fatalf("events after Last-Event-ID 13 = %+v", events)
	}
}

func TestLiveStreamWithoutBroker(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	if resp, _ := get(t, h, "/live/stream"); resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("status = %d", resp.StatusCode)
	}
}

// A stream the page opens again passes the last id as ?after= (R-2 to R-4).
func TestLiveStreamResumesFromAfterParameter(t *testing.T) {
	server, path := startLiveServer(t)
	insertMessage(t, path, "router", 3, "missed while asleep")
	events := collect(eventReader(openStream(t, server.URL+"/live/stream?sev=3&after=13", "").Body), 1, 2*time.Second)
	if len(events) != 1 || events[0].id != "15" || !strings.Contains(events[0].data, "missed while asleep") {
		t.Fatalf("events after=13 = %+v", events)
	}
	// Last-Event-ID wins over ?after= (the browser's own reconnect).
	events = collect(eventReader(openStream(t, server.URL+"/live/stream?sev=3&after=1", "13").Body), 2, time.Second)
	if len(events) != 1 || events[0].id != "15" {
		t.Fatalf("events with Last-Event-ID 13 and after=1 = %+v", events)
	}
}

// After a gap longer than the backfill the stream starts with the latest
// messages instead of the oldest missed ones.
func TestLiveStreamSkipsLongGaps(t *testing.T) {
	server, path := startLiveServer(t)
	for i := range liveBackfill + 20 {
		insertMessage(t, path, "flood", 6, fmt.Sprintf("message %d", i))
	}
	const latest = 14 + liveBackfill + 20
	events := collect(eventReader(openStream(t, server.URL+"/live/stream?after=2", "").Body), liveBackfill, 3*time.Second)
	if len(events) != liveBackfill {
		t.Fatalf("%d events, want %d", len(events), liveBackfill)
	}
	if first, want := events[0].id, fmt.Sprint(latest-liveBackfill+1); first != want {
		t.Errorf("first id = %s, want %s", first, want)
	}
	if last := events[len(events)-1].id; last != fmt.Sprint(latest) {
		t.Errorf("last id = %s, want %d", last, latest)
	}
	// An id above the latest (replaced database) also starts at the latest.
	events = collect(eventReader(openStream(t, server.URL+"/live/stream?after=999999", "").Body), 1, 3*time.Second)
	if len(events) != 1 || events[0].id != fmt.Sprint(latest-liveBackfill+1) {
		t.Fatalf("events after=999999 = %+v", firstEvents(events))
	}
}

func firstEvents(events []sseEvent) []sseEvent {
	if len(events) > 3 {
		return events[:3]
	}
	return events
}
