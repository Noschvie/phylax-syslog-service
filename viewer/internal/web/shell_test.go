// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/auth/authtest"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
)

// The app shell follows TasmoFleet design v2 (docs/requirements/
// responsive-web-gui-v0.5.md, section 4.1): top bar, user menu, no sidebar.

var (
	navLinkRe     = regexp.MustCompile(`<a class="tb-group" href="([^"]*)"( aria-current="page")?>([^<]+)</a>`)
	mediaWidthRe  = regexp.MustCompile(`@media \((?:max|min)-width: ([^)]+)\)`)
	breakpointSet = map[string]bool{"44.99rem": true, "45rem": true, "56.25rem": true, "68.75rem": true, "74.99rem": true, "100rem": true}
)

func TestTopBarListsThePagesInOrder(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	pages := []struct{ path, label string }{
		{"/", "Overview"}, {"/messages", "Messages"}, {"/live", "Live"}, {"/hosts", "Hosts"}, {"/service", "Service"},
	}
	for _, page := range pages {
		_, body := get(t, h, page.path)
		links := navLinkRe.FindAllStringSubmatch(body, -1)
		if len(links) != len(pages) {
			t.Fatalf("%s: %d navigation links, want %d", page.path, len(links), len(pages))
		}
		current := 0
		for i, link := range links {
			if link[1] != pages[i].path || link[3] != pages[i].label {
				t.Errorf("%s: link %d = %s %q, want %s %q", page.path, i, link[1], link[3], pages[i].path, pages[i].label)
			}
			if link[2] != "" {
				current++
				if link[3] != page.label {
					t.Errorf("%s: current page is %q, want %q", page.path, link[3], page.label)
				}
			}
		}
		if current != 1 {
			t.Errorf("%s: %d current pages, want 1", page.path, current)
		}
		assertContains(t, body, `<nav class="tb-groups" aria-label="Main">`, `<header class="top">`)
		for _, gone := range []string{`class="sidebar"`, `class="topbar"`, `theme-toggle`, `class="breadcrumbs"`} {
			if strings.Contains(body, gone) {
				t.Errorf("%s: old shell element %s", page.path, gone)
			}
		}
	}
}

func TestSkipLinkComesFirst(t *testing.T) {
	_, body := get(t, newTestHandler(t, fixtureStore(t), service.New("")), "/messages")
	afterBody := body[strings.Index(body, "<body"):]
	first := regexp.MustCompile(`<a [^>]*>`).FindString(afterBody)
	if first != `<a class="skip sr-only" href="#main">` {
		t.Errorf("first link in body = %s", first)
	}
	assertContains(t, body, `<main id="main" tabindex="-1" class="main-content">`)
}

func TestUserMenuWithoutSignIn(t *testing.T) {
	_, body := get(t, newTestHandler(t, fixtureStore(t), service.New("")), "/")
	assertContains(t, body,
		`<details class="usermenu" data-menu>`,
		`<span class="auth-badge open">No sign-in</span>`,
		// the explanation is text in the menu, not a title (T-2)
		`everyone who reaches this port can read the messages`,
		`data-theme-choice="light"`, `data-theme-choice="dark"`, `data-theme-choice="auto"`,
	)
	if strings.Contains(body, "Sign out") {
		t.Error("Sign out without sign-in")
	}
	if strings.Contains(body, `title="No Keycloak`) {
		t.Error("the No sign-in explanation is still a title")
	}
}

func TestUserMenuSignedIn(t *testing.T) {
	for _, basePath := range []string{"", "/syslog"} {
		t.Run("base path "+basePath, func(t *testing.T) {
			viewer, provider := authServerWith(t, basePath, nil)
			client := browser(t)
			signInAt(t, client, viewer.URL+basePath, provider, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}, "/")
			resp, body := fetch(t, client, http.MethodGet, viewer.URL+basePath+"/", nil, nil)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status %d", resp.StatusCode)
			}
			assertContains(t, body,
				`<summary class="um-btn" aria-label="Account: alice">`,
				`<span class="avatar" aria-hidden="true">A</span>`,
				`<div class="um-role">syslog-viewer</div>`,
				`action="`+basePath+`/auth/logout"`,
				`<button class="um-item" type="submit">Sign out</button>`,
				`href="`+basePath+`/messages"`,
			)
			if strings.Contains(body, "No sign-in") {
				t.Error("No sign-in shown to a signed-in user")
			}
		})
	}
}

func TestSignInPageHasNoNavigation(t *testing.T) {
	viewer, _ := authServerWith(t, "", nil)
	_, body := fetch(t, browser(t), http.MethodGet, viewer.URL+"/", nil, nil)
	assertContains(t, body, "Sign in with Keycloak", `<summary class="um-btn um-plain">`)
	if strings.Contains(body, `class="tb-groups"`) {
		t.Error("the sign-in page lists the pages")
	}
}

// S-12: heading and card of the sign-in page form one block that the
// stylesheet centres on the screen.
func TestSignInPageIsOneCentredBlock(t *testing.T) {
	viewer, _ := authServerWith(t, "", nil)
	_, body := fetch(t, browser(t), http.MethodGet, viewer.URL+"/", nil, nil)
	start := strings.Index(body, `<div class="auth-center">`)
	if start < 0 {
		t.Fatal("no auth-center block")
	}
	block := body[start:]
	heading := strings.Index(block, `class="page-heading"`)
	card := strings.Index(block, `class="info-panel panel auth-panel"`)
	if heading < 0 || card < heading {
		t.Errorf("heading and card are not inside the block in this order (heading %d, card %d)", heading, card)
	}
}

func TestCrumbsOnlyBelowTheTopLevel(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	for _, path := range []string{"/", "/messages", "/live", "/hosts", "/service"} {
		if _, body := get(t, h, path); strings.Contains(body, `class="crumbs"`) {
			t.Errorf("%s draws crumbs", path)
		}
	}
	_, body := get(t, h, "/messages/10")
	assertContains(t, body,
		`<nav class="crumbs" aria-label="Breadcrumb">`,
		`<a href="/messages">Messages</a><span class="crumb-separator" aria-hidden="true">/</span>`,
		`<span aria-current="page">#10</span>`,
	)
	// Opened from a filtered list, the first crumb leads back to it (L-4).
	_, body = get(t, h, "/messages/10?host=nas&range=all")
	assertContains(t, body, `<a href="/messages?host=nas&amp;range=all">Messages</a>`)
}

// The top-level pages carry no eyebrow above the title, as in TasmoFleet: the
// brand and the active tab already name the app and the page (#154). The
// message detail page keeps its "MESSAGE #id" eyebrow.
func TestEyebrowOnlyOnTheDetailPage(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	for _, path := range []string{"/", "/messages", "/live", "/hosts", "/service"} {
		_, body := get(t, h, path)
		heading := body[strings.Index(body, `class="page-heading"`):]
		heading = heading[:strings.Index(heading, "</h1>")]
		if strings.Contains(heading, `class="eyebrow"`) {
			t.Errorf("%s draws an eyebrow above the title", path)
		}
	}
	_, body := get(t, h, "/messages/10")
	assertContains(t, body, `<div class="eyebrow">MESSAGE #10</div>`)
}

// Media queries use the rem breakpoints of section 3.1, never px (G-12).
func TestMediaQueriesUseTheBreakpointList(t *testing.T) {
	css, err := os.ReadFile("static/app.css")
	if err != nil {
		t.Fatal(err)
	}
	matches := mediaWidthRe.FindAllStringSubmatch(string(css), -1)
	if len(matches) == 0 {
		t.Fatal("no width media queries found")
	}
	for _, m := range matches {
		if !breakpointSet[m[1]] {
			t.Errorf("media query width %s is not in the breakpoint list", m[1])
		}
	}
	js, err := os.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile(`matchMedia\("\((?:max|min)-width: ([^)]+)\)"\)`).FindAllStringSubmatch(string(js), -1) {
		if !breakpointSet[m[1]] {
			t.Errorf("app.js media query width %s is not in the breakpoint list", m[1])
		}
	}
}

func TestAccessDeniedPageHasNoNavigation(t *testing.T) {
	viewer, provider := authServer(t)
	client := browser(t)
	signInAs(t, client, viewer, provider, authtest.User{Username: "bob", Roles: []string{"other"}}, "/")
	_, body := fetch(t, client, http.MethodGet, viewer.URL+"/", nil, nil)
	assertContains(t, body, `<div class="um-role">no access</div>`, `<button class="um-item" type="submit">Sign out</button>`)
	if strings.Contains(body, `class="tb-groups"`) {
		t.Error("the access-denied page lists the pages")
	}
}

// Below 45rem the phone header opens a navigation drawer and an account
// sheet (S-6a); both are dialogs in every page that lists the pages.
func TestPhoneHeaderDrawerAndSheet(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	for path, area := range map[string]string{"/": "Overview", "/live": "Live", "/messages/10": "Messages"} {
		_, body := get(t, h, path)
		assertContains(t, body,
			`<button class="ph-btn ph-menu" type="button" data-dialog="nav-drawer" aria-label="Open navigation" aria-haspopup="dialog">`,
			`<span class="ph-title">`+area+`</span>`,
			`data-dialog="account-sheet" aria-haspopup="dialog" aria-label="No sign-in"`,
			`<dialog id="nav-drawer" class="drawer" aria-label="Navigation">`,
			`<button class="dr-close" type="button" data-close aria-label="Close navigation">×</button>`,
			`<dialog id="account-sheet" class="sheet" aria-label="Account">`,
		)
		drawer := body[strings.Index(body, `<dialog id="nav-drawer"`):strings.Index(body, `<dialog id="account-sheet"`)]
		items := regexp.MustCompile(`<a class="dr-item" href="([^"]*)"( aria-current="page")?>([^<]+)</a>`).FindAllStringSubmatch(drawer, -1)
		if len(items) != 5 {
			t.Fatalf("%s: %d drawer links, want 5", path, len(items))
		}
		current := ""
		for _, item := range items {
			if item[2] != "" {
				current += item[3]
			}
		}
		if current != area {
			t.Errorf("%s: current drawer entry %q, want %q", path, current, area)
		}
		if strings.Count(body, `data-theme-choice="auto"`) != 3 {
			t.Errorf("%s: theme control not in menu, drawer and sheet", path)
		}
	}
}

func TestPhoneSheetSignedIn(t *testing.T) {
	viewer, provider := authServer(t)
	client := browser(t)
	signInAs(t, client, viewer, provider, authtest.User{Username: "alice", Roles: []string{"syslog-viewer"}}, "/")
	_, body := fetch(t, client, http.MethodGet, viewer.URL+"/", nil, nil)
	assertContains(t, body,
		`aria-label="Account: alice"><span class="avatar" aria-hidden="true">A</span></button>`,
		`<button class="dr-item" type="submit">Sign out</button>`,
	)
	if n := strings.Count(body, `<button class="um-item" type="submit">Sign out</button>`); n != 2 {
		t.Errorf("Sign out in %d user menus, want 2 (menu and sheet)", n)
	}
	// The sign-in and access-denied pages have no phone navigation.
	viewer, _ = authServer(t)
	_, body = fetch(t, browser(t), http.MethodGet, viewer.URL+"/", nil, nil)
	if strings.Contains(body, `class="ph"`) || strings.Contains(body, "nav-drawer") {
		t.Error("the sign-in page has the phone navigation")
	}
}

// A database error is reachable without hover (T-2): the segment links to
// /healthz, which names the error.
func TestStatusBarDatabaseErrorIsALink(t *testing.T) {
	var b strings.Builder
	view := StatusBarView{DatabaseError: "database is locked"}
	if err := statusBarLive(view).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	assertContains(t, b.String(),
		`<a class="status-segment status-db" href="/healthz" hx-boost="false" aria-label="Database not available: database is locked">`,
		`not available · details`,
	)
	if strings.Contains(b.String(), `title="database is locked"`) {
		t.Error("the database error is still a tooltip")
	}
}
