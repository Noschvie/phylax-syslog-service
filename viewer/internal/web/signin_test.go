// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/auth"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/auth/authtest"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/config"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
)

// authServer runs the viewer with sign-in against the test provider.
func authServer(t *testing.T) (*httptest.Server, *authtest.Provider) {
	t.Helper()
	return authServerAt(t, "")
}

// authServerAt runs the viewer below basePath ("" for the root).
func authServerAt(t *testing.T, basePath string) (*httptest.Server, *authtest.Provider) {
	t.Helper()
	return authServerWith(t, basePath, nil)
}

// authServerWith is authServerAt with changes to the dependencies (service,
// token) applied by adjust before the handler is built.
func authServerWith(t *testing.T, basePath string, adjust func(*Dependencies)) (*httptest.Server, *authtest.Provider) {
	t.Helper()
	provider := authtest.New(t)
	viewer := httptest.NewUnstartedServer(nil)
	viewer.Start()
	t.Cleanup(viewer.Close)
	svc := auth.New(config.OIDCConfig{
		IssuerURL:    provider.Issuer,
		ClientID:     provider.ClientID,
		ClientSecret: provider.ClientSecret,
		CallbackURL:  viewer.URL + basePath + "/auth/callback",
		RequiredRole: "syslog-viewer",
		CookieSecure: false,
		BasePath:     basePath,
	})
	deps := Dependencies{
		Store:    fixtureStore(t),
		Service:  service.New(""),
		Auth:     svc,
		BasePath: basePath,
		Location: time.UTC,
		Version:  "test",
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:      func() time.Time { return fixtureNow },
	}
	if adjust != nil {
		adjust(&deps)
	}
	viewer.Config.Handler = NewHandler(deps)
	return viewer, provider
}

// browser is an HTTP client with cookies that does not follow redirects.
func browser(t *testing.T) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func fetch(t *testing.T, client *http.Client, method, target string, form url.Values, header map[string]string) (*http.Response, string) {
	t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, target, body)
	if err != nil {
		t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

// signInAs runs the browser through /auth/login, the provider and the
// callback, and returns where the viewer sent it afterwards.
func signInAs(t *testing.T, client *http.Client, viewer *httptest.Server, provider *authtest.Provider, user authtest.User, next string) *http.Response {
	t.Helper()
	return signInAt(t, client, viewer.URL, provider, user, next)
}

// signInAt is signInAs for a viewer at baseURL (server URL and base path).
func signInAt(t *testing.T, client *http.Client, baseURL string, provider *authtest.Provider, user authtest.User, next string) *http.Response {
	t.Helper()
	resp, _ := fetch(t, client, http.MethodGet, baseURL+"/auth/login?next="+url.QueryEscape(next), nil, nil)
	if resp.StatusCode != http.StatusFound {
		t.Fatalf("login: status %d", resp.StatusCode)
	}
	callback := provider.Authorize(t, resp.Header.Get("Location"), user)
	resp, body := fetch(t, client, http.MethodGet, callback, nil, nil)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("callback: status %d: %s", resp.StatusCode, body)
	}
	return resp
}

func TestPagesRequireSignIn(t *testing.T) {
	viewer, _ := authServer(t)
	client := browser(t)
	for _, path := range []string{"/", "/messages?host=nas", "/messages/1", "/hosts", "/live", "/service"} {
		resp, body := fetch(t, client, http.MethodGet, viewer.URL+path, nil, nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		}
		assertContains(t, body, "Sign in with Keycloak", `hx-boost="false"`)
		if strings.Contains(body, "Kernel panic") || strings.Contains(body, "No sign-in") || strings.Contains(body, "status-bar") {
			t.Errorf("%s: messages, open notice or status bar shown without sign-in", path)
		}
	}
	_, body := fetch(t, client, http.MethodGet, viewer.URL+"/messages?host=nas", nil, nil)
	assertContains(t, body, `href="/auth/login?next=%2Fmessages%3Fhost%3Dnas"`)

	// Not protected: health check, static files.
	for _, path := range []string{"/healthz", "/static/app.css"} {
		if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+path, nil, nil); resp.StatusCode != http.StatusOK {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		}
	}
	// htmx navigation: full reload of the page; the live stream: plain 401.
	resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/hosts", nil, map[string]string{"HX-Request": "true"})
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("HX-Redirect") != "/hosts" {
		t.Errorf("htmx: status %d, HX-Redirect %q", resp.StatusCode, resp.Header.Get("HX-Redirect"))
	}
	if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/live/stream", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("stream: status %d", resp.StatusCode)
	}
	// The status badge polls in the background: reload the current page
	// instead of redirecting to the fragment.
	resp, body = fetch(t, client, http.MethodGet, viewer.URL+"/service/status", nil, map[string]string{"HX-Request": "true"})
	if resp.StatusCode != http.StatusUnauthorized || resp.Header.Get("HX-Refresh") != "true" || resp.Header.Get("HX-Redirect") != "" {
		t.Errorf("badge: status %d, HX-Refresh %q, HX-Redirect %q", resp.StatusCode, resp.Header.Get("HX-Refresh"), resp.Header.Get("HX-Redirect"))
	}
	if strings.Contains(body, "status-segment") {
		t.Error("status bar shows the service status without sign-in")
	}
}

func TestSignInWithRoleShowsPagesAndReturnsToNext(t *testing.T) {
	viewer, provider := authServer(t)
	client := browser(t)

	resp := signInAs(t, client, viewer, provider, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}, "/messages?host=nas")
	if loc := resp.Header.Get("Location"); loc != "/messages?host=nas" {
		t.Errorf("redirect after sign-in = %q", loc)
	}
	var session *http.Cookie
	for _, c := range resp.Cookies() {
		if c.Name == "phylax_viewer_session" {
			session = c
		}
	}
	if session == nil || !session.HttpOnly || session.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie = %+v", session)
	}

	resp, body := fetch(t, client, http.MethodGet, viewer.URL+"/messages?host=nas&range=all", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertContains(t, body, "Backup finished", "alice", `action="/auth/logout"`, `name="csrf_token"`)

	csp := resp.Header.Get("Content-Security-Policy")
	if !strings.Contains(csp, "form-action 'self' "+provider.Server.URL) {
		t.Errorf("CSP form-action does not allow the provider: %s", csp)
	}
}

func TestSignInWithoutRoleIsForbidden(t *testing.T) {
	viewer, provider := authServer(t)
	client := browser(t)
	signInAs(t, client, viewer, provider, authtest.User{Username: "bob", Roles: []string{"other"}}, "/")
	for _, path := range []string{"/", "/messages", "/live"} {
		resp, body := fetch(t, client, http.MethodGet, viewer.URL+path, nil, nil)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s: status %d", path, resp.StatusCode)
		}
		assertContains(t, body, "Access denied", "bob has no access", "<code>syslog-viewer</code>", "Sign out")
		if strings.Contains(body, "Kernel panic") {
			t.Errorf("%s: messages shown without role", path)
		}
	}
	if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/live/stream", nil, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("stream: status %d", resp.StatusCode)
	}
}

func TestLogout(t *testing.T) {
	viewer, provider := authServer(t)
	client := browser(t)
	signInAs(t, client, viewer, provider, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}, "/")

	_, body := fetch(t, client, http.MethodGet, viewer.URL+"/", nil, nil)
	csrf := body[strings.Index(body, `name="csrf_token" value="`)+len(`name="csrf_token" value="`):]
	csrf = csrf[:strings.Index(csrf, `"`)]

	// A forged request without the token does not end the session.
	if resp, _ := fetch(t, client, http.MethodPost, viewer.URL+"/auth/logout", url.Values{"csrf_token": {"forged"}}, nil); resp.StatusCode != http.StatusForbidden {
		t.Errorf("forged logout: status %d", resp.StatusCode)
	}
	if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/", nil, nil); resp.StatusCode != http.StatusOK {
		t.Fatalf("session ended by a forged logout: %d", resp.StatusCode)
	}

	resp, _ := fetch(t, client, http.MethodPost, viewer.URL+"/auth/logout", url.Values{"csrf_token": {csrf}}, nil)
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("logout: status %d", resp.StatusCode)
	}
	end, _ := url.Parse(resp.Header.Get("Location"))
	if !strings.HasPrefix(end.String(), provider.Issuer+"/protocol/openid-connect/logout") ||
		end.Query().Get("id_token_hint") == "" || end.Query().Get("post_logout_redirect_uri") != viewer.URL+"/" {
		t.Errorf("logout redirect = %s", end)
	}
	if resp, _ := fetch(t, client, http.MethodGet, viewer.URL+"/", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("after logout: status %d", resp.StatusCode)
	}
}

func TestCallbackRejectsForeignState(t *testing.T) {
	viewer, provider := authServer(t)
	attacker, victim := browser(t), browser(t)
	resp, _ := fetch(t, attacker, http.MethodGet, viewer.URL+"/auth/login", nil, nil)
	callback := provider.Authorize(t, resp.Header.Get("Location"), authtest.User{Username: "mallory", Roles: []string{"syslog-viewer"}})
	// Login CSRF: the victim opens the attacker's callback link.
	resp, body := fetch(t, victim, http.MethodGet, callback, nil, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("foreign callback: status %d", resp.StatusCode)
	}
	assertContains(t, body, "started in another browser")
	if resp, _ := fetch(t, victim, http.MethodGet, viewer.URL+"/", nil, nil); resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("victim got a session: %d", resp.StatusCode)
	}

	resp, body = fetch(t, browser(t), http.MethodGet, viewer.URL+"/auth/callback?error=access_denied", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized || !strings.Contains(body, "access_denied") {
		t.Errorf("provider error: status %d", resp.StatusCode)
	}
}

func TestWithoutSignInShowsNotice(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	resp, body := get(t, h, "/")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	assertContains(t, body, "No sign-in")
	for _, path := range []string{"/auth/login", "/auth/callback"} {
		if resp, _ := get(t, h, path); resp.StatusCode != http.StatusSeeOther {
			t.Errorf("%s without sign-in: status %d", path, resp.StatusCode)
		}
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "form-action 'self'") {
		t.Errorf("CSP = %s", csp)
	}
}

func TestLoginShowsErrorWhenProviderUnreachable(t *testing.T) {
	h := NewHandler(Dependencies{
		Store:   fixtureStore(t),
		Service: service.New(""),
		Auth: auth.New(config.OIDCConfig{
			IssuerURL: "http://127.0.0.1:1/realms/x", ClientID: "c", ClientSecret: "s",
			CallbackURL: "http://v/auth/callback", RequiredRole: "syslog-viewer",
		}),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	resp, body := get(t, h, "/auth/login?next=/hosts")
	if resp.StatusCode != http.StatusBadGateway {
		t.Errorf("status %d", resp.StatusCode)
	}
	assertContains(t, body, "Keycloak is not reachable", `href="/auth/login?next=%2Fhosts"`)
}
