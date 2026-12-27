// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/live"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

// fixtureNow lies shortly after the last message of the contract fixture
// (npm run fixture:db, see internal/store/store_test.go).
var fixtureNow = time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)

func fixtureStore(t *testing.T) *store.Store {
	t.Helper()
	s := store.New(fixtureCopy(t))
	t.Cleanup(func() { s.Close() })
	return s
}

// fixtureCopy copies the contract fixture into a temporary directory.
func fixtureCopy(t *testing.T) string {
	t.Helper()
	source := os.Getenv("PHYLAX_FIXTURE_DB")
	if source == "" {
		source = filepath.Join("..", "..", "..", "build", "fixture", "syslog.db")
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatalf("contract fixture %s missing: run `npm run fixture:db` in the repository root first (%v)", source, err)
	}
	path := filepath.Join(t.TempDir(), "syslog.db")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func newTestHandler(t *testing.T, s *store.Store, svc *service.Client) http.Handler {
	t.Helper()
	return newTestHandlerWith(t, s, svc, nil)
}

func newTestHandlerWith(t *testing.T, s *store.Store, svc *service.Client, broker *live.Broker) http.Handler {
	t.Helper()
	vienna, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	return NewHandler(Dependencies{
		Store:          s,
		Service:        svc,
		Location:       vienna,
		Live:           broker,
		HostQuietAfter: 30 * time.Minute,
		Version:        "test",
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:            func() time.Time { return fixtureNow },
	})
}

func get(t *testing.T, h http.Handler, target string) (*http.Response, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	resp := rec.Result()
	body, _ := io.ReadAll(resp.Body)
	return resp, string(body)
}

func fakeService(t *testing.T, code int, health service.Health) *service.Client {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		json.NewEncoder(w).Encode(health)
	}))
	t.Cleanup(server.Close)
	return service.New(server.URL)
}

func assertContains(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("body does not contain %q", want)
		}
	}
}

func TestOverviewShowsCountsAndServiceHealth(t *testing.T) {
	svc := fakeService(t, http.StatusOK, service.Health{
		Status:  "ok",
		Version: "2026.12.01.3",
		Checks:  map[string]service.Check{"udp": {Status: "ok", Message: "listening"}},
	})
	resp, body := get(t, newTestHandler(t, fixtureStore(t), svc), "/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Errorf("content type = %q", ct)
	}
	assertContains(t, body,
		"<title>Overview",
		"Healthy", "Version 2026.12.01.3",
		`href="/service"`, // the service card links to the service page
		"<svg",            // hourly chart
		"router", "tasmota-9FBF00",
		`href="/messages?host=router&amp;range=15m"`,
		`href="/messages?range=24h"`,
		"Europe/Vienna (CET)",
	)
	if strings.Contains(body, "Database not available") {
		t.Error("overview reports the fixture as unavailable")
	}
	// The figures refresh themselves every minute while the tab is visible.
	assertContains(t, body,
		// hx-disinherit keeps the boosted links inside from inheriting hx-select and
		// hx-swap, which would leave an empty page after a click.
		`<div id="overview-content" hx-get="/" hx-trigger="refresh" hx-select="#overview-content" hx-swap="outerHTML" hx-disinherit="hx-select hx-swap" data-refresh="60">`,
		"Service status and messages of the last 24 hours · updated "+fixtureNow.In(mustVienna(t)).Format("15:04"),
	)
	// The health checks moved to the service page (#95).
	if strings.Contains(body, "Health checks") || strings.Contains(body, "listening") {
		t.Error("overview still shows the health checks")
	}
}

func TestServicePageShowsHealthChecks(t *testing.T) {
	svc := fakeService(t, http.StatusOK, service.Health{
		Status:  "degraded",
		Version: "2026.12.01.3",
		Checks: map[string]service.Check{
			"udp":       {Status: "ok", Message: "listening"},
			"retention": {Status: "degraded", Message: "last run failed"},
		},
	})
	resp, body := get(t, newTestHandler(t, fixtureStore(t), svc), "/service")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	assertContains(t, body,
		"<title>Service",
		`class="tb-group" href="/service" aria-current="page"`,
		"Health checks", "Degraded", "Version 2026.12.01.3",
		`<span class="status-indicator degraded"></span> 1 of 2 passed`,
		"listening", "last run failed",
		// refreshes itself while the page is open
		`hx-get="/service" hx-trigger="refresh" hx-select="#service-content" hx-swap="outerHTML" hx-disinherit="hx-select hx-swap" data-refresh="30"`,
	)
	// checks are sorted by name
	if strings.Index(body, "retention") > strings.Index(body, "udp") {
		t.Error("checks are not sorted by name")
	}
}

func TestHealthCheckSummary(t *testing.T) {
	for _, tc := range []struct {
		statuses         []string
		label, indicator string
	}{
		{[]string{"ok", "ok"}, "2 of 2 passed", ""},
		{[]string{"ok", "degraded", "ok"}, "2 of 3 passed", "degraded"},
		{[]string{"fail", "degraded", "ok"}, "1 of 3 passed", "fail"},
		{[]string{"degraded", "fail"}, "0 of 2 passed", "fail"},
	} {
		state := ServiceState{Configured: true, Reachable: true}
		for _, status := range tc.statuses {
			state.Checks = append(state.Checks, NamedCheck{Status: status})
		}
		if label, indicator := state.ChecksLabel(), state.ChecksIndicator(); label != tc.label || indicator != tc.indicator {
			t.Errorf("%v: %q, %q; want %q, %q", tc.statuses, label, indicator, tc.label, tc.indicator)
		}
	}
}

func TestServicePageStates(t *testing.T) {
	s := fixtureStore(t)
	cases := []struct {
		name string
		svc  *service.Client
		want []string
	}{
		{"not configured", service.New(""), []string{"Not configured", "Set SYSLOG_SERVICE_URL to show the health checks"}},
		{"no checks", fakeService(t, http.StatusOK, service.Health{Status: "ok", Version: "x"}), []string{"Healthy", "No checks", "The service reports no health checks."}},
		{"unreachable", service.New("http://127.0.0.1:1"), []string{"Unreachable", "Not available", "The service did not answer."}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := get(t, newTestHandler(t, s, tc.svc), "/service")
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d", resp.StatusCode)
			}
			assertContains(t, body, tc.want...)
		})
	}
}

func TestStatusBar(t *testing.T) {
	s := fixtureStore(t)

	// Every page has the status bar; its live part loads after the page.
	_, body := get(t, newTestHandler(t, s, service.New("")), "/hosts")
	assertContains(t, body,
		`<footer class="status-bar" aria-label="Status">`,
		`hx-get="/service/status" hx-trigger="load" hx-swap="outerHTML"`,
		"times in Europe/Vienna (CET)",
		`<span class="status-version" title="Phylax Syslog Viewer">test</span>`,
	)
	// The top bar has no service badge any more.
	if strings.Contains(body, "service-badge") {
		t.Error("top bar still shows the service badge")
	}

	cases := []struct {
		name string
		svc  *service.Client
		want []string
	}{
		{"healthy", fakeService(t, http.StatusOK, service.Health{Status: "ok", Version: "2026.12.02.1"}),
			[]string{`class="status-indicator "`, "Healthy · 2026.12.02.1", `aria-label="Syslog service status: Healthy"`}},
		{"degraded", fakeService(t, http.StatusOK, service.Health{Status: "degraded", Version: "x"}),
			[]string{`class="status-indicator degraded"`, "Degraded · x"}},
		{"failing", fakeService(t, http.StatusServiceUnavailable, service.Health{Status: "fail", Version: "x"}),
			[]string{`class="status-indicator fail"`, "Failing · x"}},
		{"unreachable", service.New("http://127.0.0.1:1"),
			[]string{`class="status-indicator unknown"`, `<span class="status-detail">Unreachable</span>`}},
		{"not configured", service.New(""),
			[]string{`class="status-indicator muted"`, `<span class="status-detail">Not configured</span>`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := get(t, newTestHandler(t, s, tc.svc), "/service/status")
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d", resp.StatusCode)
			}
			assertContains(t, body, tc.want...)
			// service links to its page; database with size and count
			assertContains(t, body, `href="/service"`, "<strong>Database</strong>", " · 14 messages")
			// a fragment that keeps polling, not a page
			assertContains(t, body, `hx-get="/service/status" hx-trigger="refresh" hx-swap="outerHTML" data-refresh="30"`)
			if strings.Contains(body, "<html") {
				t.Error("status bar is rendered as a full page")
			}
		})
	}

	// A missing database shows a red dot, the service segment stays.
	missing := store.New(filepath.Join(t.TempDir(), "missing.db"))
	t.Cleanup(func() { missing.Close() })
	_, body = get(t, newTestHandler(t, missing, service.New("")), "/service/status")
	assertContains(t, body, `class="status-indicator fail"`, "not available", "Not configured")
}

func TestOverviewServiceStates(t *testing.T) {
	s := fixtureStore(t)
	cases := []struct {
		name string
		svc  *service.Client
		want string
	}{
		{"not configured", service.New(""), "Not configured"},
		{"degraded", fakeService(t, http.StatusOK, service.Health{Status: "degraded", Version: "x"}), "Degraded"},
		{"failing", fakeService(t, http.StatusServiceUnavailable, service.Health{Status: "fail", Version: "x"}), "Failing"},
		{"unreachable", service.New("http://127.0.0.1:1"), "Unreachable"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, body := get(t, newTestHandler(t, s, tc.svc), "/")
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status = %d", resp.StatusCode)
			}
			assertContains(t, body, tc.want)
		})
	}
}

func TestPagesShowNoticeWhenDatabaseIsMissing(t *testing.T) {
	missing := store.New(filepath.Join(t.TempDir(), "missing.db"))
	t.Cleanup(func() { missing.Close() })
	h := newTestHandler(t, missing, service.New(""))
	for _, target := range []string{"/", "/messages", "/messages/1", "/hosts", "/live"} {
		resp, body := get(t, h, target)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status = %d", target, resp.StatusCode)
		}
		assertContains(t, body, "SYSLOG_DB_ENABLED=true")
	}
}

func TestMessagesListAndFilters(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))

	resp, body := get(t, h, "/messages")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	assertContains(t, body,
		"Kernel panic - not syncing",
		"Grüße aus der Küche",
		"sev-0",
		// the host cell links to the host filter
		`href="/messages?host=router&amp;range=24h"`,
		`RECEIVED <span class="zone">CET</span>`,
	)

	_, body = get(t, h, "/messages?host=nas")
	assertContains(t, body, "Backup finished", "from nas")
	if strings.Contains(body, "Kernel panic") {
		t.Error("host filter shows messages of other hosts")
	}

	_, body = get(t, h, "/messages?sev=0")
	assertContains(t, body, "Kernel panic")
	if strings.Contains(body, "Backup finished") {
		t.Error("severity filter shows less severe messages")
	}

	_, body = get(t, h, "/messages?q=link+dow")
	assertContains(t, body, "WIF: link down")
	if strings.Contains(body, "Kernel panic") {
		t.Error("search shows non-matching messages")
	}

	// Invalid values are ignored instead of failing.
	resp, body = get(t, h, "/messages?sev=99&fac=x&range=forever&before=-1")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("invalid query: status = %d", resp.StatusCode)
	}
	assertContains(t, body, "Kernel panic")
}

func TestMessagesSearchSyntaxErrorIsHandled(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	resp, _ := get(t, h, `/messages?q=%22%28%29*+OR+NEAR%28`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestHealthz(t *testing.T) {
	resp, body := get(t, newTestHandler(t, fixtureStore(t), service.New("")), "/healthz")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, body %s", resp.StatusCode, body)
	}
	var report map[string]string
	if err := json.Unmarshal([]byte(body), &report); err != nil {
		t.Fatal(err)
	}
	if report["status"] != "ok" || report["version"] != "test" {
		t.Errorf("report = %v", report)
	}

	missing := store.New(filepath.Join(t.TempDir(), "missing.db"))
	t.Cleanup(func() { missing.Close() })
	resp, body = get(t, newTestHandler(t, missing, service.New("")), "/healthz")
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("missing database: status = %d", resp.StatusCode)
	}
	assertContains(t, body, `"status":"fail"`)
}

func TestSecurityHeadersOnAllResponses(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	for _, target := range []string{"/", "/messages", "/messages/1", "/hosts", "/live", "/service", "/service/status", "/healthz", "/static/app.css", "/nope"} {
		resp, _ := get(t, h, target)
		csp := resp.Header.Get("Content-Security-Policy")
		if !strings.Contains(csp, "script-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
			t.Errorf("%s: CSP = %q", target, csp)
		}
		if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: nosniff missing", target)
		}
		if resp.Header.Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: X-Frame-Options missing", target)
		}
	}
}

func TestStaticFilesAndNotFound(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	for _, file := range []string{"app.css", "app.js", "htmx.min.js", "favicon.svg", "geist-latin.woff2"} {
		resp, _ := get(t, h, "/static/"+file)
		if resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status = %d", file, resp.StatusCode)
		}
		if resp.Header.Get("Cache-Control") != "public, max-age=3600" {
			t.Errorf("%s: Cache-Control = %q", file, resp.Header.Get("Cache-Control"))
		}
	}
	for _, target := range []string{"/nope", "/static/missing.css"} {
		if resp, _ := get(t, h, target); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: status = %d", target, resp.StatusCode)
		}
	}
}

func TestAssetURLsCarryTheVersion(t *testing.T) {
	release := NewHandler(Dependencies{Store: fixtureStore(t), Service: service.New(""), Version: "2026.12.02.1",
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Now: func() time.Time { return fixtureNow }})
	_, body := get(t, release, "/hosts")
	assertContains(t, body,
		`href="/static/app.css?v=2026.12.02.1"`,
		`src="/static/app.js?v=2026.12.02.1"`,
		`src="/static/htmx.min.js?v=2026.12.02.1"`,
		`href="/static/favicon.svg?v=2026.12.02.1"`,
		// the font URLs must match the ones in app.css, which carry no version
		`href="/static/geist-latin.woff2" as="font"`,
	)

	// Development builds use the start time, so a restart loads new files.
	for _, version := range []string{"", "dev", "development"} {
		if got := assetVersion(version, fixtureNow); got == version || got == "" {
			t.Errorf("assetVersion(%q) = %q", version, got)
		}
	}
	if a, b := assetVersion("dev", fixtureNow), assetVersion("dev", fixtureNow.Add(time.Second)); a == b {
		t.Errorf("development asset version does not change with the start time: %q", a)
	}

	// Versioned URLs are cached for a year, others for an hour.
	resp, _ := get(t, release, "/static/app.css?v=2026.12.02.1")
	if got := resp.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("versioned: Cache-Control = %q", got)
	}
	resp, _ = get(t, release, "/static/geist-latin.woff2")
	if got := resp.Header.Get("Cache-Control"); got != "public, max-age=3600" {
		t.Errorf("unversioned: Cache-Control = %q", got)
	}
}

func TestListPagesFitTheViewport(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	for _, target := range []string{"/messages", "/hosts", "/live"} {
		_, body := get(t, h, target)
		assertContains(t, body, `<div class="app-shell fit-viewport">`, `class="table-scroll"`)
	}
	// Pages that are read as a whole keep scrolling the page.
	for _, target := range []string{"/", "/messages/1", "/service"} {
		_, body := get(t, h, target)
		if strings.Contains(body, "fit-viewport") {
			t.Errorf("%s: page is limited to the viewport", target)
		}
	}
}

func TestRowTextIsOneLineAndLimited(t *testing.T) {
	if got := rowText("a\r\nb\tc"); got != "a ⏎ b c" {
		t.Errorf("rowText = %q", got)
	}
	long := strings.Repeat("ä", rowTextMax+10)
	got := rowText(long)
	if utf8.RuneCountInString(got) != rowTextMax+1 || !strings.HasSuffix(got, "…") {
		t.Errorf("long text: %d runes, suffix %q", utf8.RuneCountInString(got), got[len(got)-3:])
	}
	if short := strings.Repeat("x", rowTextMax); rowText(short) != short {
		t.Error("text at the limit is cut")
	}
}

func mustVienna(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}
