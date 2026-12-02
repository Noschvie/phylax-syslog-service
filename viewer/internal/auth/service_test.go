// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/auth/authtest"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/config"
)

func newService(p *authtest.Provider) *Service {
	return New(config.OIDCConfig{
		IssuerURL:    p.Issuer,
		ClientID:     p.ClientID,
		ClientSecret: p.ClientSecret,
		CallbackURL:  "http://viewer.test/auth/callback",
		RequiredRole: "syslog-viewer",
		CookieSecure: true,
	})
}

// signIn runs the whole flow and returns the result of CompleteLogin.
func signIn(t *testing.T, s *Service, p *authtest.Provider, user authtest.User, next string) (string, *Session, string, error) {
	t.Helper()
	authURL, state, err := s.BeginLogin(context.Background(), next)
	if err != nil {
		t.Fatal(err)
	}
	callback, _ := url.Parse(p.Authorize(t, authURL, user))
	if callback.Query().Get("state") != state {
		t.Fatalf("state %q in callback, %q returned", callback.Query().Get("state"), state)
	}
	return s.CompleteLogin(context.Background(), state, callback.Query().Get("code"))
}

func TestDisabledWithoutIssuer(t *testing.T) {
	s := New(config.OIDCConfig{})
	if s.Enabled() {
		t.Fatal("enabled without issuer")
	}
	if _, _, err := s.BeginLogin(context.Background(), "/"); err == nil {
		t.Fatal("BeginLogin succeeded without configuration")
	}
}

func TestSignInWithRole(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	id, session, next, err := signIn(t, s, p, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}, "/messages?host=nas")
	if err != nil {
		t.Fatal(err)
	}
	if !session.Authorized || session.Username != "alice" || session.CSRFToken == "" || id == "" {
		t.Errorf("session = %+v", session)
	}
	if next != "/messages?host=nas" {
		t.Errorf("next = %q", next)
	}
	if d := time.Until(session.ExpiresAt); d < SessionDuration-time.Minute || d > SessionDuration {
		t.Errorf("session expires in %s", d)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(s.Cookie(id, session.ExpiresAt))
	if got := s.Session(req); got != session {
		t.Errorf("Session() = %v", got)
	}
}

func TestSignInWithoutRoleIsNotAuthorized(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	for name, user := range map[string]authtest.User{
		"no roles":      {Username: "bob"},
		"other role":    {Username: "bob", Roles: []string{"admin"}},
		"role spelling": {Username: "bob", Roles: []string{"Syslog-Viewer"}},
	} {
		_, session, _, err := signIn(t, s, p, user, "/")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if session.Authorized {
			t.Errorf("%s: authorized without the client role", name)
		}
	}
}

func TestSignInRejectsInvalidTokens(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	cases := map[string]authtest.User{
		"token for another client": {Username: "eve", Roles: []string{"syslog-viewer"}, AuthorizedParty: "other-client"},
		"wrong nonce":              {Username: "eve", Roles: []string{"syslog-viewer"}, Nonce: "replayed"},
	}
	for name, user := range cases {
		if _, _, _, err := signIn(t, s, p, user, "/"); err == nil {
			t.Errorf("%s: sign-in succeeded", name)
		}
	}
}

func TestCompleteLoginRejectsUnknownOrReusedState(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	authURL, state, err := s.BeginLogin(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	callback, _ := url.Parse(p.Authorize(t, authURL, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}))
	code := callback.Query().Get("code")
	if _, _, _, err := s.CompleteLogin(context.Background(), "forged", code); err == nil {
		t.Error("unknown state accepted")
	}
	// The forged attempt does not consume the real flow; reusing it does.
	if _, _, _, err := s.CompleteLogin(context.Background(), state, code); err != nil {
		t.Fatalf("real state: %v", err)
	}
	if _, _, _, err := s.CompleteLogin(context.Background(), state, code); err == nil {
		t.Error("state accepted twice")
	}
}

func TestExpiredFlowAndSession(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	now := time.Now()
	s.now = func() time.Time { return now }
	authURL, state, err := s.BeginLogin(context.Background(), "/")
	if err != nil {
		t.Fatal(err)
	}
	callback, _ := url.Parse(p.Authorize(t, authURL, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}))
	now = now.Add(authFlowDuration + time.Second)
	if _, _, _, err := s.CompleteLogin(context.Background(), state, callback.Query().Get("code")); err == nil {
		t.Error("expired flow accepted")
	}

	now = time.Now()
	id, session, _, err := signIn(t, s, p, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}, "/")
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(s.Cookie(id, session.ExpiresAt))
	now = now.Add(SessionDuration)
	if s.Session(req) != nil {
		t.Error("expired session still active")
	}
}

func TestLogout(t *testing.T) {
	p := authtest.New(t)
	s := newService(p)
	id, session, _, err := signIn(t, s, p, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}, "/")
	if err != nil {
		t.Fatal(err)
	}
	if _, result := s.Logout(id, "wrong"); result != LogoutInvalidCSRF {
		t.Errorf("wrong CSRF: %v", result)
	}
	if _, result := s.Logout(id, ""); result != LogoutInvalidCSRF {
		t.Errorf("empty CSRF: %v", result)
	}
	idToken, result := s.Logout(id, session.CSRFToken)
	if result != LogoutDone || idToken == "" {
		t.Errorf("logout = %v, id token %q", result, idToken)
	}
	if _, result := s.Logout(id, session.CSRFToken); result != LogoutNoSession {
		t.Errorf("second logout = %v", result)
	}

	end, _ := url.Parse(s.EndSessionURL(context.Background(), idToken, s.PostLogoutURL()))
	q := end.Query()
	if !strings.HasPrefix(end.String(), p.Issuer+"/protocol/openid-connect/logout?") ||
		q.Get("id_token_hint") != idToken || q.Get("client_id") != p.ClientID ||
		q.Get("post_logout_redirect_uri") != "http://viewer.test/" {
		t.Errorf("end session URL = %s", end)
	}
	if s.ProviderOrigin() != p.Server.URL {
		t.Errorf("provider origin = %q", s.ProviderOrigin())
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                     "/",
		"/messages?host=nas":   "/messages?host=nas",
		"/live":                "/live",
		"//evil.example":       "/",
		"/\\evil.example":      "/",
		"https://evil.example": "/",
		"messages":             "/",
		"/auth/login":          "/",
		"/x\r\nSet-Cookie: a":  "/",
	} {
		if got := SafeNext(in); got != want {
			t.Errorf("SafeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestInternalURLRewritesProviderRequests(t *testing.T) {
	p := authtest.New(t)
	// The browser-facing issuer does not resolve; the container reaches the
	// realm through the internal URL. The metadata still names the public issuer.
	s := New(config.OIDCConfig{
		IssuerURL:    p.Issuer,
		InternalURL:  p.Issuer,
		ClientID:     p.ClientID,
		ClientSecret: p.ClientSecret,
		CallbackURL:  "http://viewer.test/auth/callback",
		RequiredRole: "syslog-viewer",
	})
	if _, _, _, err := signIn(t, s, p, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}, "/"); err != nil {
		t.Fatal(err)
	}

	var seen string
	transport := issuerTransport{
		base: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			seen = r.URL.String()
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody, Request: r}, nil
		}),
		issuerURL:   "https://keycloak.example.org/realms/Tasmofleet",
		internalURL: "http://keycloak:8080/realms/Tasmofleet",
	}
	req := httptest.NewRequest(http.MethodGet, "https://keycloak.example.org/realms/Tasmofleet/protocol/openid-connect/certs", nil)
	if _, err := transport.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	if seen != "http://keycloak:8080/realms/Tasmofleet/protocol/openid-connect/certs" {
		t.Errorf("rewritten to %s", seen)
	}
	other := httptest.NewRequest(http.MethodGet, "https://keycloak.example.org/realms/Other/x", nil)
	transport.RoundTrip(other)
	if seen != "https://keycloak.example.org/realms/Other/x" {
		t.Errorf("other realm rewritten to %s", seen)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestCookiePathsAndPostLogoutURL(t *testing.T) {
	root := New(config.OIDCConfig{CallbackURL: "https://syslog.example.org/auth/callback"})
	below := New(config.OIDCConfig{CallbackURL: "https://server.example.com/syslog/auth/callback", BasePath: "/syslog"})
	for _, tc := range []struct {
		name                 string
		s                    *Service
		session, state, post string
	}{
		{"root", root, "/", "/auth", "https://syslog.example.org/"},
		{"base path", below, "/syslog", "/syslog/auth", "https://server.example.com/syslog/"},
	} {
		if got := tc.s.Cookie("id", time.Now().Add(time.Hour)).Path; got != tc.session {
			t.Errorf("%s: session cookie path %q, want %q", tc.name, got, tc.session)
		}
		if got := tc.s.ClearCookie().Path; got != tc.session {
			t.Errorf("%s: cleared session cookie path %q, want %q", tc.name, got, tc.session)
		}
		if got := tc.s.StateCookie("state").Path; got != tc.state {
			t.Errorf("%s: state cookie path %q, want %q", tc.name, got, tc.state)
		}
		if got := tc.s.ClearStateCookie().Path; got != tc.state {
			t.Errorf("%s: cleared state cookie path %q, want %q", tc.name, got, tc.state)
		}
		if got := tc.s.PostLogoutURL(); got != tc.post {
			t.Errorf("%s: post-logout URL %q, want %q", tc.name, got, tc.post)
		}
	}
}
