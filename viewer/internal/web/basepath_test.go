// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/auth/authtest"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
)

func newBasePathHandler(t *testing.T, basePath string) http.Handler {
	t.Helper()
	return NewHandler(Dependencies{
		Store:          fixtureStore(t),
		Service:        service.New(""),
		Location:       time.UTC,
		HostQuietAfter: 30 * time.Minute,
		BasePath:       basePath,
		Version:        "test",
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:            func() time.Time { return fixtureNow },
	})
}

func TestAppURL(t *testing.T) {
	root := context.Background()
	below := context.WithValue(root, basePathKey{}, "/syslog")
	for _, tc := range []struct {
		ctx  context.Context
		path string
		want string
	}{
		{root, "/", "/"},
		{root, "/messages?host=nas", "/messages?host=nas"},
		{below, "/", "/syslog/"},
		{below, "/messages?host=nas", "/syslog/messages?host=nas"},
		{below, "/static/app.css", "/syslog/static/app.css"},
	} {
		if got := string(appURL(tc.ctx, tc.path)); got != tc.want {
			t.Errorf("appURL(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

// internalURL finds URLs in attributes that point into the viewer.
var internalURL = regexp.MustCompile(`(?:href|src|action|hx-get|data-live-stream|data-href|data-copy-url)="(/[^"]*)"`)

func TestBasePathPagesLinkBelowBasePath(t *testing.T) {
	h := newBasePathHandler(t, "/syslog")
	for _, path := range []string{"/syslog/", "/syslog/messages?range=all", "/syslog/messages/1", "/syslog/hosts", "/syslog/live?host=nas", "/syslog/service", "/syslog/service/status"} {
		resp, body := get(t, h, path)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: status %d", path, resp.StatusCode)
		}
		matches := internalURL.FindAllStringSubmatch(body, -1)
		if len(matches) == 0 {
			t.Fatalf("%s: no internal links found", path)
		}
		for _, m := range matches {
			if !strings.HasPrefix(m[1], "/syslog/") {
				t.Errorf("%s: link %q is not below the base path", path, m[1])
			}
		}
	}

	_, body := get(t, h, "/syslog/")
	assertContains(t, body, `href="/syslog/static/app.css?v=`, `src="/syslog/static/htmx.min.js?v=`,
		`href="/syslog/"`, `href="/syslog/messages"`, `href="/syslog/live"`, `href="/syslog/hosts"`,
		`href="/syslog/messages?host=router&amp;range=15m"`)
	_, body = get(t, h, "/syslog/messages?range=all")
	assertContains(t, body, `action="/syslog/messages"`, `href="/syslog/messages/`, `data-href="/syslog/messages/`)
	_, body = get(t, h, "/syslog/messages/1")
	assertContains(t, body, `data-copy-url="/syslog/messages/1"`,
		`<dt>Host</dt><dd><a href="/syslog/messages?host=nas&amp;range=15m">nas</a></dd>`,
		`<a href="/syslog/messages?host=nas&amp;range=all">All messages of nas</a>`)
	_, body = get(t, h, "/syslog/hosts")
	assertContains(t, body, `href="/syslog/messages?host=nas&amp;range=15m"`)
	_, body = get(t, h, "/syslog/live?host=nas")
	assertContains(t, body, `action="/syslog/live"`, `data-live-stream="/syslog/live/stream?host=nas"`)
	_, body = get(t, h, "/syslog/service")
	assertContains(t, body, `href="/syslog/service"`, `hx-get="/syslog/service/status"`, `hx-get="/syslog/service"`)
	_, body = get(t, h, "/syslog/service/status")
	assertContains(t, body, `href="/syslog/service"`, `hx-get="/syslog/service/status"`)
}

func TestBasePathRouting(t *testing.T) {
	h := newBasePathHandler(t, "/syslog")
	for path, want := range map[string]int{
		"/syslog/":               http.StatusOK,
		"/syslog/hosts":          http.StatusOK,
		"/syslog/static/app.css": http.StatusOK,
		"/syslog/healthz":        http.StatusOK,
		"/healthz":               http.StatusOK, // Docker health check (P-6)
		"/":                      http.StatusNotFound,
		"/messages":              http.StatusNotFound,
		"/static/app.css":        http.StatusNotFound,
		"/syslogx/":              http.StatusNotFound,
		"/syslog/nothing":        http.StatusNotFound,
	} {
		resp, _ := get(t, h, path)
		if resp.StatusCode != want {
			t.Errorf("%s: status %d, want %d", path, resp.StatusCode, want)
		}
		if resp.Header.Get("Content-Security-Policy") == "" {
			t.Errorf("%s: security headers missing", path)
		}
	}
	resp, _ := get(t, h, "/syslog")
	if resp.StatusCode != http.StatusMovedPermanently || resp.Header.Get("Location") != "/syslog/" {
		t.Errorf("/syslog: status %d, location %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}

func TestRootWithoutBasePathIsUnchanged(t *testing.T) {
	h := newBasePathHandler(t, "")
	_, body := get(t, h, "/")
	for _, m := range internalURL.FindAllStringSubmatch(body, -1) {
		if strings.HasPrefix(m[1], "/syslog") {
			t.Errorf("link %q has a base path", m[1])
		}
	}
	assertContains(t, body, `href="/static/app.css?v=`, `href="/messages"`)
}

func TestBasePathSignInFlow(t *testing.T) {
	viewer, provider := authServerAt(t, "/syslog")
	app := viewer.URL + "/syslog"
	client := browser(t)

	// Without session: sign-in page with the login link below the base path,
	// and HX-Redirect with the full path for htmx navigation.
	resp, body := fetch(t, client, http.MethodGet, app+"/messages?host=nas", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertContains(t, body, `href="/syslog/auth/login?next=%2Fmessages%3Fhost%3Dnas"`)
	resp, _ = fetch(t, client, http.MethodGet, app+"/hosts", nil, map[string]string{"HX-Request": "true"})
	if got := resp.Header.Get("HX-Redirect"); got != "/syslog/hosts" {
		t.Errorf("HX-Redirect = %q", got)
	}

	// The state cookie is limited to the sign-in routes below the base path.
	resp, _ = fetch(t, client, http.MethodGet, app+"/auth/login?next=%2Fhosts", nil, nil)
	if c := cookieNamed(resp, "phylax_viewer_auth_state"); c == nil || c.Path != "/syslog/auth" {
		t.Errorf("state cookie = %+v", c)
	}
	authorize, _ := url.Parse(resp.Header.Get("Location"))
	if got := authorize.Query().Get("redirect_uri"); got != app+"/auth/callback" {
		t.Errorf("redirect_uri = %q", got)
	}

	resp = signInAt(t, client, app, provider, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}, "/messages?host=nas")
	if loc := resp.Header.Get("Location"); loc != "/syslog/messages?host=nas" {
		t.Errorf("redirect after sign-in = %q", loc)
	}
	if c := cookieNamed(resp, "phylax_viewer_session"); c == nil || c.Path != "/syslog" {
		t.Errorf("session cookie = %+v", c)
	}

	resp, body = fetch(t, client, http.MethodGet, app+"/messages?host=nas&range=all", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("signed in: status %d", resp.StatusCode)
	}
	assertContains(t, body, "Backup finished", `action="/syslog/auth/logout"`)

	csrf := body[strings.Index(body, `name="csrf_token" value="`)+len(`name="csrf_token" value="`):]
	csrf = csrf[:strings.Index(csrf, `"`)]
	resp, _ = fetch(t, client, http.MethodPost, app+"/auth/logout", url.Values{"csrf_token": {csrf}}, nil)
	if c := cookieNamed(resp, "phylax_viewer_session"); c == nil || c.Path != "/syslog" || c.MaxAge >= 0 {
		t.Errorf("cleared session cookie = %+v", c)
	}
	end, _ := url.Parse(resp.Header.Get("Location"))
	if got := end.Query().Get("post_logout_redirect_uri"); got != app+"/" {
		t.Errorf("post_logout_redirect_uri = %q", got)
	}
}

func cookieNamed(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}
