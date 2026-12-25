# Phylax Syslog Viewer – Responsive Web GUI Requirements

> **Archived.** Superseded by [responsive-web-gui.md](../responsive-web-gui.md).

**Version:** 0.4
**Date:** 1 December 2026
**Status:** Approved – all decisions taken (section 9)
**Scope:** Desktop and iPad refinement of the existing viewer (`viewer/`)
**Basis:** [viewer-design-v0.2.md](../../design/viewer-design-v0.2.md), TasmoFleet product family UI

---

## 1. Objective

Refine the existing Phylax Syslog Viewer for desktop, laptop and iPad without changing its architecture.

This is an incremental refinement, not a redesign. The viewer stays a read-only, server-rendered Go application (templ, HTMX, SSE) in the TasmoFleet visual language.

### 1.1 Out of Scope

- Changes to the syslog service, the UDP ingestion or the logging protocol.
- Changes to the database schema, indexes or the full-text search (the database is the contract, design §3.2).
- New functions beyond the read-only scope of design §1.1 (no editing, deleting, alerting or configuration).
- A new frontend framework or build step (no npm bundling for the viewer itself).
- Phone layouts below 680 px beyond "remains usable" (the existing 680 px breakpoint stays).
- Localisation; the UI stays in English.

## 2. Current State and Gaps

Analysis of branch `development` (viewer as merged), 1 December 2026.

### 2.1 Already Fulfilled

| Topic | Implementation |
| --- | --- |
| App shell in TasmoFleet style | `layout.templ`: sidebar, top bar with breadcrumbs, theme toggle |
| Light and dark theme, choice persisted | `data-theme`, `localStorage` key `phylax-syslog-theme` |
| Live updates via SSE, no table reload | `GET /live/stream`, rows rendered server-side, inserted at the top |
| Resume after reconnect without gaps or duplicates | `id:` per event, `Last-Event-ID` → backlog (`web.go` `backlog`), duplicate check on `data-id` in `app.js` |
| Pause/resume with pending counter | `data-live-pause`, "n new while paused" |
| Visible connection state | `data-live-status` with `aria-live="polite"` |
| Bounded live table | `data-live-max` (default 500 rows) |
| Filters kept across navigation | filters are query parameters, `hx-boost` navigation |
| Severity with text label, monospace messages | `.severity.sev-N`, Geist Mono |
| Message detail with full text and context | `/messages/{id}` |
| Reduced motion | `prefers-reduced-motion` respected |
| Browser tests | Playwright `flows.spec.js`, `visual.spec.js` |

### 2.2 Gaps

| ID | Gap | Evidence |
| --- | --- | --- |
| G-1 | No base path support; all URLs absolute to `/` | `/static/…`, `action="/live"`, `/auth/logout` in templates; routes in `web.go`; cookies with `Path: "/"` and `Path: "/auth"` |
| G-2 | System theme not respected | `<html data-theme="light">` fixed; no `prefers-color-scheme` evaluation |
| G-3 | Theme flash on load in dark mode | `app.js` loaded with `defer`; theme applied after first paint |
| G-4 | Touch targets below 44 px | `.button` 34 px, `.nav-item` 38 px, `.theme-toggle` 31 px, `.button.small` 30 px |
| G-5 | iPad portrait (820 px) falls into the 680–900 px band | fixed 205 px sidebar leaves about 570 px for a six-column table |
| G-6 | Live stream not reopened after back/forward cache restore | stream closed on `pagehide`, reopened only on `DOMContentLoaded`/`htmx:afterSettle`, not on `pageshow` |
| G-7 | No recovery after iPad sleep beyond EventSource retry | no `visibilitychange` handling; closed stream shows "Disconnected – reload the page" |
| G-8 | Hover-only information | `title` on "No sign-in" badge (`cursor: help`), full message text only in `title` of `.message-text` |
| G-9 | Viewport height on iPadOS Safari | `.app-shell { min-height: 100vh }` (toolbar overlap) |
| G-10 | Tests cover one viewport only | Playwright `viewport: 1440 × 900`, Chromium only |

## 3. Target Devices and Viewports

| Name | Viewport (CSS px) | Playwright project |
| --- | --- | --- |
| Desktop | 1920 × 1080 | `desktop` |
| Laptop | 1366 × 768 | `laptop` |
| iPad landscape | 1180 × 820 | `ipad-landscape` |
| iPad portrait | 820 × 1180 | `ipad-portrait` |

- Breakpoints depend on viewport width only, never on user agent or device detection.
- Intermediate widths between 680 and 1920 px must work without layout breaks.
- Target browsers: current Chrome, Firefox and Edge on desktop; Safari on iPadOS 17 or later.

## 4. Requirements

Priorities: **M** = must (release blocker), **S** = should, **C** = could.

### 4.1 Layout and Navigation

| ID | Prio | Requirement |
| --- | --- | --- |
| L-1 | M | Above 1180 px: unchanged sidebar layout (236 px). |
| L-2 | M | From 681 to 1180 px the sidebar becomes an icon rail of about 64 px (D-1): icon with a short visible label below it, no tooltips, brand reduced to the mark, version label hidden. The content area is at least 640 px wide at 820 px. |
| L-2a | M | Above 1180 px the full sidebar returns; the rail is a pure CSS breakpoint, no JavaScript and no stored state. |
| L-3 | M | No horizontal page scrolling at any reference viewport. Tables may scroll horizontally inside `.table-scroll` only if columns cannot be hidden (see M-4). |
| L-4 | M | The current page stays marked (`aria-current="page"`); navigation keeps the filter query of the target page where it was last used (existing behaviour, must not regress). |
| L-5 | S | Use `min-height: 100dvh` with `100vh` as fallback; respect `env(safe-area-inset-*)` in sidebar and top bar. |
| L-6 | S | Top bar actions (user, sign out, theme) stay reachable at 820 px without wrapping into two lines. |

### 4.2 Messages and Live Table

| ID | Prio | Requirement |
| --- | --- | --- |
| M-1 | M | Columns in this order: received, host, severity, facility, tag, message (unchanged). |
| M-2 | M | Desktop and laptop: dense table, one line per message, message column takes the remaining width. |
| M-3 | M | Severity badge always with text label; colours per section 5. |
| M-4 | M | At widths ≤ 900 px (iPad portrait) facility and tag move from their own columns into a secondary line below the message text, in the subtle text colour (D-3). Below 680 px the existing behaviour stays. |
| M-5 | M | The full message text is reachable without hover. Message list: the time link opens the detail page (existing, D-4). Live view: a tap on the message cell expands the row inline to the full text (`white-space: pre-wrap`) with a link to the detail page; a second tap collapses it (D-4). |
| M-5a | M | The inline expansion is a `<button>` with `aria-expanded`, works with keyboard (Enter/Space) and survives new rows being inserted above it. |
| M-6 | S | Filter bar on iPad portrait collapsible; collapsed state shows the number of active filters. |
| M-7 | S | Hosts table: same responsive rules as the message table (counts right-aligned; sender column hidden on iPad portrait, today only below 680 px). |
| M-8 | – | No column sorting and no adjustable column widths in this release (D-2). The order stays newest first with keyset paging by `id`. |

### 4.3 Live View

| ID | Prio | Requirement |
| --- | --- | --- |
| R-1 | M | Keep the current SSE design (server-rendered rows, `Last-Event-ID` backlog, `data-live-max`). |
| R-2 | M | Reopen the stream on `pageshow` with `event.persisted === true` (fixes G-6). |
| R-3 | M | On `visibilitychange` to visible: if the EventSource is `CLOSED`, open a new one with the last received id so that the backlog fills the gap (fixes G-7). |
| R-4 | M | Replace "Disconnected – reload the page" with a "Reconnect" button that reopens the stream without page reload. |
| R-5 | M | Connection states with text and indicator: Connecting, Live, Paused, Reconnecting, Disconnected. |
| R-6 | S | Scroll position: when the user has scrolled down in the live table, new rows are inserted without moving the visible rows; a "n new – back to top" hint appears instead of auto-scrolling. |
| R-7 | S | Pending rows while paused stay capped at `data-live-max` (existing); the counter shows when the cap was reached ("500+ new while paused"). |

### 4.4 Touch and Interaction

| ID | Prio | Requirement |
| --- | --- | --- |
| T-1 | M | At widths ≤ 1180 px all interactive elements have a hit area of at least 44 × 44 CSS px (padding or `::before` extension allowed; visual size may stay smaller). |
| T-2 | M | No information exclusively in `title` or on hover (fixes G-8). The "No sign-in" explanation becomes a tap-able disclosure or visible text. |
| T-3 | M | Hover effects are wrapped in `@media (hover: hover)`. |
| T-4 | S | Sign out remains the only state-changing action; it needs no confirmation dialog but must not sit directly next to the theme toggle with less than 8 px spacing. |

### 4.5 Themes and Accessibility

| ID | Prio | Requirement |
| --- | --- | --- |
| A-1 | M | Without a stored choice, the theme follows `prefers-color-scheme` (fixes G-2). |
| A-2 | M | The theme is set before first paint by a small inline or blocking script in `<head>`, compatible with the CSP (hash or nonce) (fixes G-3). |
| A-3 | M | Text contrast at least 4.5:1, large text and badge borders at least 3:1, in both themes. |
| A-4 | M | Visible keyboard focus (`:focus-visible`) on all interactive elements. |
| A-5 | M | The theme toggle cycles through three states: system → light → dark → system (D-5). "System" removes the stored choice; the icon and `aria-label` show the current state ("Theme: system", "Theme: light", "Theme: dark"). |

### 4.6 Reverse Proxy and Base Path

This work package is part of this release (D-6). It changes routing, cookies and the sign-in flow, not only the GUI, so it is implemented and tested separately from the visual changes.

| ID | Prio | Requirement |
| --- | --- | --- |
| P-1 | M | New variable `BASE_PATH` (default empty = `/`), normalised to a leading slash and no trailing slash. |
| P-2 | M | All generated URLs (static files, navigation, forms, detail links, SSE stream, HTMX requests, redirects) use the base path. Templates use one helper, no string concatenation in templates. |
| P-3 | M | Session cookie path = `BASE_PATH` or `/`; state cookie path = `BASE_PATH + "/auth"`. |
| P-4 | M | Start-up check: `OIDC_CALLBACK_URL` must end in `BASE_PATH + "/auth/callback"`; otherwise the viewer refuses to start with a clear message. |
| P-5 | M | The viewer does not trust `X-Forwarded-*` for URL generation; external URLs come from configuration (`OIDC_CALLBACK_URL`), internal links are relative to `BASE_PATH`. `OIDC_COOKIE_SECURE` stays the switch for HTTPS. |
| P-6 | M | `/healthz` is available both at `/healthz` and `BASE_PATH + "/healthz"` (Docker health check stays unchanged). |
| P-7 | S | Documentation: NPM example for `https://server.example.com/syslog/` in `docs/deployment.md`, including the required Keycloak redirect URI. |

### 4.7 Performance

| ID | Prio | Requirement |
| --- | --- | --- |
| F-1 | M | The targets of design §9 remain met (list < 200 ms, live latency ≤ 2 s, viewer memory < 50 MB). |
| F-2 | M | Live view: a burst of 1,000 messages within 10 s keeps the page responsive (no long task > 200 ms in Chromium performance trace); DOM rows never exceed `data-live-max`. |
| F-3 | M | No new runtime dependency besides HTMX; total static JS stays below 80 KB uncompressed. |
| F-4 | C | Virtual scrolling only if F-2 cannot be met otherwise. |

## 5. Severity Colours

The existing `.sev-N` classes are the single source. Each badge shows the name as text.

| Level | Name | Today (`app.css`) | Target |
| ---: | --- | --- | --- |
| 0 | Emergency | `--bad` on `--bad-soft` | `--bad` on `--bad-soft`, bold |
| 1 | Alert | `--bad` on `--bad-soft` | `--bad` on `--bad-soft`, bold |
| 2 | Critical | `--bad` on `--bad-soft` | unchanged |
| 3 | Error | `--bad` on `--bad-soft` | unchanged |
| 4 | Warning | `--warn` on `--warn-soft` | unchanged |
| 5 | Notice | `--accent` on `--accent-soft` | unchanged |
| 6 | Informational | neutral badge | unchanged |
| 7 | Debug | `--subtle` text | unchanged |

Levels 0–3 look identical today. The only change is a bold label for 0 and 1, so that the rare top levels stand out without new colours. All combinations are checked against A-3 in phase 1.

## 6. Technical Constraints

- Stack stays: Go, templ, HTMX (`hx-boost`), SSE, plain CSS, small vanilla JS in `app.js`.
- Backend interfaces, routes (except the base path prefix), database access and the service stay unchanged.
- The CSP in `securityHeaders` stays strict; inline script for A-2 only with hash or nonce.
- CSS may be split into modules (tokens, layout, components, responsive) if it stays one served file or a few files without a build step. File names are not prescribed.
- Every change keeps `go test ./...` and the existing Playwright flows green.

## 7. Testing

### 7.1 Playwright

- Projects for the four viewports of section 3, each in light and dark (`colorScheme`).
- The icon rail (L-2), the secondary line (M-4) and the inline expansion (M-5) are covered by visual snapshots at 820 and 1180 px.
- Add a WebKit project for the two iPad viewports (`hasTouch: true`, `isMobile: false`).
- Visual snapshots for overview, messages, message detail, hosts, live and sign-in in every project.
- New flows:
  - live stream recovers after `page.goBack()`/`goForward()` (bfcache) and after simulated `visibilitychange`;
  - "Reconnect" button after the stream was closed by the server;
  - theme follows `prefers-color-scheme` without stored choice, no flash (screenshot at `domcontentloaded`);
  - theme toggle cycles system → light → dark → system and the choice survives navigation;
  - inline expansion in the live view opens, closes and stays open while new rows arrive;
  - all interactive elements ≥ 44 × 44 px at 820 and 1180 px (automated bounding box check);
  - no horizontal scrollbar on `document.scrollingElement` at all reference viewports;
  - base path: full sign-in, navigation, filter and live flow under `/syslog/` behind a minimal proxy in the e2e setup;
  - no console errors in any flow.

### 7.2 Go Tests

- URL helper and base path normalisation (P-1, P-2).
- Cookie paths (P-3) and start-up check (P-4).
- `/healthz` under both paths (P-6).

## 8. Acceptance Criteria

The refinement is complete when:

1. All **M** requirements are implemented.
2. All Playwright projects of section 7.1 pass, including the new flows.
3. At every reference viewport: no horizontal page scroll, no clipped control, top bar on one line.
4. All interactive elements pass the 44 px check at 820 and 1180 px.
5. Contrast check (axe-core or equivalent) shows no contrast violations in either theme.
6. The live view recovers within 5 s after bfcache restore, tab switch and server restart without duplicates or gaps (checked by message ids).
7. The full flow works under `BASE_PATH=/syslog` behind Nginx Proxy Manager with Keycloak.
8. Performance targets F-1 and F-2 are met on the reference host.
9. No new browser console errors; `go test ./...` passes.

## 9. Decisions

| ID | Question | Decision |
| --- | --- | --- |
| D-1 | Sidebar between 681 and 1180 px | Icon rail of about 64 px with short visible labels (L-2, L-2a) |
| D-2 | Sorting and adjustable column widths | Not in this release; keyset paging by `id` and the fixed schema make other sort orders expensive (M-8) |
| D-3 | Facility and tag on iPad portrait | Secondary line below the message (M-4) |
| D-4 | Long messages in the list | Inline expansion on tap in the live view; detail page only in the message list (M-5, M-5a) |
| D-5 | Theme toggle states | Three states: system, light, dark (A-5) |
| D-6 | Base path in the same release | Yes, as separate work package 3a (section 4.6) |

## 10. Phases

| Phase | Content | Deliverable |
| --- | --- | --- |
| 1 | Verify section 2 against the code at the start of the work | confirmed gap list (update section 2 if the code changed) |
| 2 | Mockups or screenshots for 820 and 1180 px (navigation, message list, live view) | approved layout |
| 3a | Base path (section 4.6) with Go and e2e tests | merged PR |
| 3b | Live view robustness (section 4.3) | merged PR |
| 3c | Layout, touch, themes (sections 4.1, 4.2, 4.4, 4.5) | merged PR |
| 4 | Playwright projects and new flows (section 7), validation against section 8 | test report in `docs/`, updated screenshots |

3a, 3b and 3c are independent and can be reviewed separately.

## 11. Notes for AI-assisted Implementation

- Read [viewer-design-v0.2.md](../../design/viewer-design-v0.2.md) and this document before changing code.
- Work one phase per branch; present the plan for a phase before making larger changes.
- Do not assume TasmoFleet's code structure; reuse only its visual language.
- Keep changes inside `viewer/` and `docs/`.
