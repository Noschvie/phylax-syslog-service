# Phylax Syslog Viewer – Responsive Web GUI Requirements

**Version:** 0.9
**Date:** 27 December 2026
**Status:** Approved – all decisions taken (section 9); D-7 to D-12 and D-13 to D-17 on 6 December 2026
**Scope:** Desktop and iPad refinement of the existing viewer (`viewer/`)
**Basis:** [viewer-design-v0.2.md](../design/viewer-design-v0.2.md), TasmoFleet design system (`docs/spec/design-system.md` in `hellwand/tasmofleet`, reference version 0.66.0 – section 1.2)

---

This is the current version. The file name carries no version number, so links stay valid; the number above and a "Changes" section record every new version. Older versions: [v0.5](archive/responsive-web-gui-v0.5.md), [v0.4](archive/responsive-web-gui-v0.4.md); v0.6 to v0.8 are in the git history.

## 0. Changes from v0.8

| Area | v0.8 | v0.9 | Issue |
| --- | --- | --- | --- |
| Tiles of the service page (M-9) | health checks with their own kind of header and without a state; second dot at the top right of the other two | same header in all tiles: title, state with one dot, details | #238 |

## 0.1 Changes from v0.7 (in v0.8)

| Area | v0.7 | v0.8 | Issue |
| --- | --- | --- | --- |
| Service page (M-9) | tiles for the syslog service and its health checks, each with its own height | third tile for the MQTT broker; one row of equal height | #236 |

## 0.2 Changes from v0.6 (in v0.7)

| Area | v0.6 | v0.7 | Issue |
| --- | --- | --- | --- |
| Device names (M-7) | from a JSON file (`DEVICES_FILE`); column hidden without loaded entries | from the Tasmota discovery via MQTT (`MQTT_BROKER`); column shown whenever `MQTT_BROKER` is set, also while no device is known, so that live rows always match the table header | #230 |
| TasmoFleet reference (1.2) | commit `7431709` (6 December 2026) | version 0.66.0; brings the colours, text colours and phone type scale of 0.59 to 0.60, already in the viewer (#206), no change to the shell of S-1 to S-12. Line heights, button spacing and focus ring follow with #232 | #206, #232 |

## 0.3 Changes from v0.5 (in v0.6)

Five findings from the review of the implemented v0.5 (test report `responsive-web-gui-test-report.md`, 6 December 2026). Everything else of v0.5 is unchanged, including the TasmoFleet reference commit. The content width (D-18, #156) was added after the approval.

| Area | v0.5 | v0.6 | Issue |
| --- | --- | --- | --- |
| Sign-in and access denied | page heading and card in the normal flow of `main`, top left | heading and card centred on the screen (S-12, G-18) | #143 |
| Hosts table, device column | header "DEVICE", plain text | header "DEVICE NAME", linked like the host (M-7, G-19) | #144 |
| Live bar | Pause at the far right; one counter that switches between "n messages" and "n new while paused" | pause control next to the connection state, emphasised while paused; pending counter on the left, row count on the right (R-8, G-20) | #145 |
| Button hierarchy | not written down | one primary button per region; a view-state toggle is secondary while inactive (D-13) | – |
| Contrast | A-3: text 4.5:1, "large text and badge borders" 3:1; checked by axe-core on six pages | A-3 follows TasmoFleet: text 4.5:1, control boundaries, state fills and focus indicator 3:1, card edges, badge outlines and status dots next to a word not required; measured on every page and live state, axe-core as second net (A-3, G-21, D-16, criterion 5) | #148 |
| Content width | `main` and top bar capped at 1640 px, as in TasmoFleet | capped at 2400 px, a deliberate deviation from TasmoFleet (S-8, D-18) | #156 |
| Script size | F-3: all static JS, htmx included, below 80 KB uncompressed | the viewer's own scripts below 50 KB uncompressed, comments included; htmx outside the limit; static files with a versioned URL, cached for a year (F-3, D-17) | – |

## 0.4 Changes from v0.4 (in v0.5)

The trigger was the wish for more room for the message list. TasmoFleet, the reference of the product family, no longer has a sidebar: since its design v2 port the shell is a top bar with the page groups, an optional sub-navigation row and, on phones, a header with a navigation drawer. v0.5 adopts that shell instead of making the sidebar collapsible.

| Area | v0.4 | v0.5 |
| --- | --- | --- |
| Navigation | Sidebar 236 px; icon rail 64 px from 681 to 1180 px (L-1, L-2, L-2a, D-1) | No sidebar. TasmoFleet top bar from 45rem; below, a scrolling navigation row (must) or TasmoFleet's phone header with drawer (should) (S-1 to S-11, D-7, D-11) |
| Reference | "TasmoFleet product family UI" | One pinned TasmoFleet commit; later TasmoFleet changes are adopted deliberately (section 1.2, D-10) |
| Room for tables | Content width = window − 236 px (desktop) or − 64 px (iPad) | Content width = window, capped at 2400 px with fluid gutters (S-8, D-18) |
| Collapsible sidebar | – (asked for on 6 December 2026) | Not needed; there is no sidebar (D-9) |
| Breakpoints | px: 680, 900, 1180 | rem as in TasmoFleet: phone ≤ 44.99rem, tablet 45–74.99rem, desktop ≥ 75rem; one component breakpoint for M-4 (section 3.1) |
| Theme control | One button cycling system → light → dark (A-5, D-5) | Segmented control Light / Dark / Auto in the user menu (A-5, D-5 revised) |
| Sign out, user, "No sign-in" | Separate items in the top bar | In the user menu (S-4, S-5) |
| Breadcrumbs | Always "Phylax Syslog / page" | Only from three steps on, as in TasmoFleet (S-7) |
| Touch targets | 44 px up to 1180 px (T-1) | Unchanged, now via `--ctl` tokens; deliberate deviation from TasmoFleet (D-8) |

All other requirements of v0.4 are unchanged.

## 1. Objective

Refine the existing Phylax Syslog Viewer for desktop, laptop and iPad without changing its architecture.

This is an incremental refinement, not a redesign of the backend. The viewer stays a read-only, server-rendered Go application (templ, HTMX, SSE). Its app shell (top bar, navigation, user menu, phone header, status bar) follows the TasmoFleet design system, so that both products look and behave the same.

### 1.1 Out of Scope

- Changes to the syslog service, the UDP ingestion or the logging protocol.
- Changes to the database schema, indexes or the full-text search (the database is the contract, design §3.2).
- New functions beyond the read-only scope of design §1.1 (no editing, alerting or configuration). Host removal (issue #120) stays as implemented.
- A new frontend framework or build step (no npm bundling for the viewer itself).
- Phone layouts below 45rem beyond the navigation row (S-6), the optional phone shell (S-6a) and "remains usable".
- A `/nav` page as the drawer's fallback without JavaScript.
- TasmoFleet features without a counterpart in the viewer: sub-navigation tabs (every viewer group has one page), account page, What's new, style guide page, per-user server-side preferences.
- Localisation; the UI stays in English.

### 1.2 TasmoFleet Reference Version

The viewer follows one pinned TasmoFleet version, not its moving `main`:

| Item | Value |
| --- | --- |
| Repository | `hellwand/tasmofleet` |
| Version | 0.66.0, tag `v0.66.0`, commit `6e70bfe63f3a1f072570ef8e2397c7f77ebd55ac` (21 December 2026); until v0.6 of this document commit `7431709` |
| Binding files | `docs/spec/design-system.md`, `internal/web/ui/shell.templ`, the shell and token blocks of `internal/web/static/app.css`; for contrast `docs/spec/design-references.md` (rows 26–50) and `e2e/support/contrast.ts` (v0.6) |

- Requirements, reviews and visual comparisons refer to this version ("reference commit" in this document).
- [tasmofleet-reference.md](../design/tasmofleet-reference.md) records the colour mapping, the decisions and every intentional deviation; both files name the same version.
- A later TasmoFleet change is adopted only through a new version of this document that names the new version and lists what changes in the viewer (D-10).
- Where the viewer deviates on purpose (D-8, the phone shell as S-6a), the deviation stands until such a version removes it.

## 2. Current State and Gaps

Phase 1: verified against branch `development` at commit `c451514` on 6 December 2026. Base path support (G-1, section 4.6) was merged after v0.4 and is fulfilled; the other gaps are confirmed, some with new evidence; G-14 to G-17 are new.

### 2.1 Already Fulfilled

| Topic | Implementation |
| --- | --- |
| Light and dark theme, choice persisted | `data-theme`, `localStorage` key `phylax-syslog-theme` |
| Status bar fixed to the bottom, as in TasmoFleet | `statusBar` in `layout.templ`: service, database, time zone, version |
| Live updates via SSE, no table reload | `GET /live/stream`, rows rendered server-side, inserted at the top |
| Resume after reconnect without gaps or duplicates | `id:` per event, `Last-Event-ID` → backlog (`web.go` `backlog`), duplicate check on `data-id` in `app.js` |
| Pause/resume with pending counter | `data-live-pause`, "n new while paused" |
| Visible connection state | `data-live-status` with `aria-live="polite"` |
| Bounded live table | `data-live-max` (100 rows, `liveMaxRows` in `views.go`) |
| Base path behind a reverse proxy (P-1 to P-7) | `BASE_PATH`, `appURL` helper (`basepath.go`), cookie paths, start-up check of `OIDC_CALLBACK_URL`, `/healthz` at both paths, NPM example in `docs/deployment.md`, Playwright project `base-path` |
| Collapsible filter panel (M-6, partly) | `<details class="filter-panel">`: below 1100 px collapsed to a one-line summary of the active filters, state per page in `localStorage`; the summary names the filters instead of counting them |
| Whole message on one line in list pages | `.fit-viewport .col-message` (PR #111): messages and live show the full line, the table scrolls sideways inside its panel |
| Hosts table sortable by column, host removal | client-side sorting (PR #136, hosts only; M-8 concerns the message tables), delete dialog (#120) |
| Filters kept across navigation | filters are query parameters, `hx-boost` navigation |
| Severity with text label, monospace messages | `.severity.sev-N`, Geist Mono |
| Message detail with full text and context | `/messages/{id}` |
| Reduced motion | `prefers-reduced-motion` respected |
| Browser tests | Playwright `flows.spec.js`, `visual.spec.js` |

### 2.2 Gaps

| ID | Gap | Evidence |
| --- | --- | --- |
| ~~G-1~~ | ~~No base path support~~ – fixed, see 2.1 | – |
| G-2 | System theme not respected | `<html data-theme="light">` fixed; no `prefers-color-scheme` evaluation |
| G-3 | Theme flash on load in dark mode | `app.js` loaded with `defer`; theme applied after first paint |
| G-4 | Touch targets below 44 px | `.button` and filter fields 34 px, `.nav-item` 38 px, `.filter-clear` 32 px, `.theme-toggle` 31 px, `.button.small` 30 px (`.delete-host-btn` already 44 px) |
| G-5 | The sidebar takes 205–236 px from every table | `.sidebar` in `app.css`; at 820 px about 570 px remain for a six-column table |
| G-6 | Live stream not reopened after back/forward cache restore | stream closed on `pagehide`, reopened only on `DOMContentLoaded`/`htmx:afterSettle`; `pageshow` is used only to restore the list scroll position |
| G-7 | No recovery after iPad sleep beyond EventSource retry | `visibilitychange` only triggers the `data-refresh` parts, not the stream; a closed stream shows "Disconnected – reload the page" |
| G-8 | Hover-only information | `title` only: "No sign-in" explanation (`cursor: help`), full message text (`.message-text`), sender address on the host link, absolute time of "last seen" (hosts), service note and database error in the status bar |
| G-9 | Viewport height on iPadOS Safari | `.app-shell` and `.main-content` use `min-height: 100vh`; only the list pages (`fit-viewport`) already use `100dvh` |
| G-10 | Tests cover one viewport only | Playwright `viewport: 1440 × 900`, Chromium only |
| G-11 | Shell differs from TasmoFleet design v2 | `layout.templ` draws the v1 shell (sidebar with "WORKSPACE" caption, breadcrumb top bar); TasmoFleet removed the sidebar with design v2 (`ui.Shell`: top bar, sub-navigation, phone header, drawer) |
| G-12 | Breakpoints in px, six different values | 13 px queries: `max-width` 680 (4×), 900 (4×), 1000, 1100 (2×), `min-width` 681 and 1600; TasmoFleet allows rem breakpoints from one list only |
| G-13 | Theme and account controls differ from TasmoFleet | single cycling toggle and loose "Sign out" button; TasmoFleet has a user menu with a Light / Dark / Auto segmented control |
| G-14 | Message tables unusable on phones | below 680 px facility and tag are hidden, but the message column keeps the full line and the table scrolls sideways: at 375 px only time and host are visible (`docs/design/mockups/responsive-v0.5/screenshots/current-messages-375-light.png`) |
| G-15 | Content capped at 1200 px | `.page-body { width: min(1200px, 100%) }`: at 1920 px the tables leave about 450 px unused beside the sidebar |
| G-16 | Hover effects not limited to pointer devices | 21 `:hover` rules, none inside `@media (hover: hover)` (T-3) |
| G-17 | Neutral and accent colours differ from TasmoFleet v2 | e.g. `--ink` #1d2733 vs `--color-text` #13171c, `--accent` #3569c8 vs `oklch(0.5 0.13 250)` (S-10) |
| G-18 | Sign-in card not centred | `signin.templ`: `pageHeading` and `.auth-panel` (`max-width: 640px`) in the flow of `main` (1640 px at that time, S-8); at 1920 px the card fills the top left third, the rest of the window is empty. Same for `ForbiddenPage` (v0.6, #143) |
| G-19 | Device column of the hosts table is plain text with the header "DEVICE" | `hosts.templ` `col-device`; only the host cell links to the messages of the host (v0.6, #144) |
| G-20 | Pause control hard to find | `live.templ`: `data-live-pause` in `.pager-links` at the far right, away from `data-live-status`; `data-live-count` (`app.js` `updateCount`) shows "n messages" while live and "n new while paused" while paused (v0.6, #145) |
| G-21 | Contrast check incomplete | v0.5 test report, criterion 5: only axe-core `color-contrast` on `/`, `/messages`, `/live`, `/hosts`, `/service`, `/messages/10`; no non-text contrast (WCAG 1.4.11, no axe rule), no sign-in, access denied, delete dialog, drawer or sheet, no live state other than the first, severity levels only as far as the fixture has them, axe `incomplete` results ignored (v0.6, #148) |

## 3. Target Devices and Viewports

| Name | Viewport (CSS px) | rem (16 px) | Range | Playwright project |
| --- | --- | --- | --- | --- |
| Desktop | 1920 × 1080 | 120 | desktop | `desktop` |
| Laptop | 1366 × 768 | 85.4 | desktop | `laptop` |
| iPad landscape | 1180 × 820 | 73.75 | tablet | `ipad-landscape` |
| iPad portrait | 820 × 1180 | 51.25 | tablet | `ipad-portrait` |
| Phone (smoke only) | 375 × 812 | 23.4 | phone | `phone` |

- Breakpoints depend on viewport width only, never on user agent or device detection.
- Intermediate widths between 320 and 1920 px must work without layout breaks.
- Target browsers: current Chrome, Firefox and Edge on desktop; Safari on iPadOS 17 or later.

### 3.1 Breakpoint List

Taken from TasmoFleet (design-system.md, usage rule "Breakpoints"). Media queries use rem, never px; any other width needs a row here with its reason.

| Breakpoint | Use |
| --- | --- |
| `max-width: 44.99rem` | Phone: phone header and drawer instead of the top bar (S-6); existing phone table behaviour |
| `45rem` – `74.99rem` | Tablet: top bar; 44 px hit areas (T-1, D-8) |
| `min-width: 75rem` | Desktop: desktop control sizes |
| `max-width: 56.25rem` (900 px) | Component breakpoint for M-4 and M-7: facility and tag move into the secondary line, the sender column of the hosts table is hidden. Reason: below it a six-column table no longer fits one line per message on the iPad portrait width. |
| `max-width: 68.75rem` (1100 px) | Component breakpoint for M-6 (existing): the filter panel collapses to its summary line. Reason: below it the seven filter fields need two rows and push the table down. |

The px queries of `app.css` (680, 900, 1000, 1100, 1600 px) are replaced by this list.

## 4. Requirements

Priorities: **M** = must (release blocker), **S** = should, **C** = could.

### 4.1 App Shell and Navigation (TasmoFleet shell)

Reference: TasmoFleet 0.66.0 (section 1.2), `docs/spec/design-system.md` – "Where things live" (Shell), "Spacing, shape and layout", "Menus", "Page header, crumbs and tabs"; markup in `internal/web/ui/shell.templ`.

| ID | Prio | Requirement |
| --- | --- | --- |
| S-1 | M | The sidebar is removed. The shell is `<header class="top">` with the top bar (and the phone header, S-6a), then `<main id="main" tabindex="-1">`, then the existing status bar. The header sticks to the top of the window; its height is one token, `--header-h` (52 px plus the hairline from 45rem; below, the height of S-6 or S-6a). |
| S-2 | M | Top bar (from 45rem), 52 px, one line: brand (mark and wordmark "Phylax Syslog", link to the overview), the navigation `<nav aria-label="Main">` with Overview, Messages, Live, Hosts, Service, a flexible gap, the user menu. Navigation entries are text links 32 px high with 7 px radius; the current one carries `aria-current="page"` and the `surface-3` background. No icons, no caption, no version (the version stays in the status bar). |
| S-3 | M | No sub-navigation row: every viewer group has exactly one page, so the top-bar entry is the page link (TasmoFleet #1106). |
| S-4 | M | User menu (signed in): a `<details>` with avatar (initials), first name and caret; the panel (250 px, card radius 10, `--shadow-lg`) holds name and role line (`syslog-viewer`), the theme control (A-5), and Sign out as the last entry. Escape and a click elsewhere close it; it opens without JavaScript. |
| S-5 | M | Without sign-in (`OIDC_ISSUER_URL` empty) the same menu button shows a "No sign-in" badge instead of the avatar; its panel holds the explanation as visible text (fixes G-8 for the badge), and the theme control. No Sign out. |
| S-6 | M | Phone (below 45rem), minimum: the top bar keeps brand and user menu on one line; the five navigation entries move into a second row that scrolls sideways (TasmoFleet's pattern for strips that do not fit), the current entry scrolled into view. No JavaScript needed. |
| S-6a | S | Phone, full TasmoFleet shell (replaces S-6 when implemented): phone header 56 px with a menu button (burger, "Open navigation") on the left, the current area's name in the middle (Overview, Messages, …; never a message id), and the avatar or "No sign-in" badge on the right. The burger opens the navigation drawer, a modal `<dialog>` with the brand, the five pages, a close button ("Close navigation", 44 px) and a foot with the theme control and Sign out; the avatar opens an account sheet with the content of S-4/S-5. Both reuse the desktop components, so they cannot say different things. No `/nav` fallback page (D-11). |
| S-7 | M | Breadcrumbs are drawn only from three steps on (TasmoFleet #1106): no trail on the five top-level pages; the message detail shows `Messages / #<id>`, host removal `Hosts / <host> / Remove`. The first crumb of the detail page carries the filter query the person left (L-4). |
| S-8 | M | `main` and the top bar are at most 2400 px wide (TasmoFleet: 1640 px; deviation D-18) with `clamp(12px, 2.4cqw, 32px)` gutters; the header and status bar backgrounds span the window. Pages with `fit-viewport` (live, messages) keep filling the height between header and status bar. |
| S-9 | M | First element in `<body>` is the skip link "Skip to content" (`.skip`), hidden until focused, leading to `#main` (WCAG 2.4.1). |
| S-10 | S | Tokens, radii and spacing of the shell follow TasmoFleet at the reference commit (`--sp-N`, `--r-*`, `--ctl`, `--header-h`); colours stay the viewer's existing tokens unless they differ from TasmoFleet's v2 values, in which case TasmoFleet's win. |
| S-11 | S | If the top bar does not fit on one line at 45rem, the first name next to the avatar is hidden first (component breakpoint added to section 3.1 with its width); the navigation entries never wrap or scroll. |
| S-12 | M | Sign-in and access denied pages: page heading, error notice and card form one block, centred horizontally and vertically between header and status bar at every reference viewport (`min-height`, not `height`, so the block scrolls when the iPad keyboard or a low window leaves too little room; side gutters on the phone). No new breakpoint (fixes G-18). |
| L-3 | M | No horizontal page scrolling at any reference viewport. Tables may scroll horizontally inside `.table-scroll` (M-2, M-4). |
| L-4 | M | The current page stays marked (`aria-current="page"`); navigation keeps the filter query of the target page where it was last used (existing behaviour, must not regress). |
| L-5 | S | Use `min-height: 100dvh` with `100vh` as fallback; respect `env(safe-area-inset-*)` in header, drawer and status bar. |

L-1, L-2, L-2a and L-6 of v0.4 are withdrawn (replaced by S-1 to S-11).

### 4.2 Messages and Live Table

| ID | Prio | Requirement |
| --- | --- | --- |
| M-1 | M | Columns in this order: received, host, severity, facility, tag, message (unchanged). |
| M-2 | M | Desktop, laptop and tablet: dense table, one line per message; the message column shows the whole line and the table scrolls sideways inside its panel (existing, PR #111). |
| M-3 | M | Severity badge always with text label; colours per section 5. |
| M-4 | M | Below the component breakpoint 56.25rem (iPad portrait) facility and tag move from their own columns into a secondary line below the message text, in the subtle text colour (D-3). Below 45rem see M-4a. |
| M-4a | S | Below 45rem (D-12) each message is a stacked block instead of a table row: time without the date, host and severity on the first line, the message on one line with ellipsis, facility and tag as the secondary line of M-4 (fixes G-14). |
| M-5 | M | The full message text is reachable without hover. Message list: the time link opens the detail page (existing, D-4). Live view: a tap on the message cell expands the row inline to the full text (`white-space: pre-wrap`) with a link to the detail page; a second tap collapses it (D-4). |
| M-5a | M | The inline expansion is a `<button>` with `aria-expanded`, works with keyboard (Enter/Space) and survives new rows being inserted above it. |
| M-6 | S | Filter bar on iPad portrait collapsible; collapsed state shows the number of active filters. |
| M-7 | S | Hosts table: same responsive rules as the message table (counts right-aligned; sender column hidden below 56.25rem). With device names enabled (`MQTT_BROKER`, #230), also while no device is known yet, the device column is headed "DEVICE NAME" (also in the message and live tables) and stays visible below 56.25rem; in the hosts table a cell with a name links to the same target as the host cell (all messages of the host, filtered by hostname), a cell without a name shows "–" without a link; sorting sorts by the name text; the link has the hit area of T-1 (fixes G-19). |
| M-8 | – | No column sorting and no adjustable column widths in this release (D-2). The order stays newest first with keyset paging by `id`. |
| M-9 | S | Service page: three tiles in the order syslog service, health checks, MQTT broker, side by side in the widths 1 : 2 : 1 and with the same height; below 56.25rem stacked in this order, each with its own height. All tiles have the same header (#238): a small title, below it the state in large type with one status dot, then the details, which start at the same height. The health checks are summed up as "n of m passed" with the dot of the worst check. The MQTT tile shows the state as text with a status dot, the number of devices, the broker address and since when, and never the credentials. A broker outage appears neither in the status bar nor in `/healthz`, because it only affects device names (#236). |

### 4.3 Live View

| ID | Prio | Requirement |
| --- | --- | --- |
| R-1 | M | Keep the current SSE design (server-rendered rows, `Last-Event-ID` backlog, `data-live-max`). |
| R-2 | M | Reopen the stream on `pageshow` with `event.persisted === true` (fixes G-6). |
| R-3 | M | On `visibilitychange` to visible: if the EventSource is `CLOSED`, open a new one with the last received id so that the backlog fills the gap (fixes G-7). |
| R-4 | M | Replace "Disconnected – reload the page" with a "Reconnect" button that reopens the stream without page reload. |
| R-5 | M | Connection states with text and indicator: Connecting, Live, Paused, Reconnecting, Disconnected. |
| R-6 | S | Scroll position: when the user has scrolled down in the live table, new rows are inserted without moving the visible rows; a "n new – back to top" hint appears instead of auto-scrolling. |
| R-7 | S | Pending rows while paused stay capped at `data-live-max` (existing); the counter shows when the cap was reached ("100+ new while paused"). |
| R-8 | M | Live bar layout (fixes G-20). Left group in this order: pause control, connection state (R-5), pending counter, Reconnect (R-4). Right: number of rows in the table ("1 message", "n messages"), in every state. Running: secondary button "Pause" with pause icon, `aria-pressed="false"`. Paused: the button reads "Resume" with play icon, `aria-pressed="true"`, and is emphasised (primary style or `--warn-soft`, D-13); the state reads "Paused · n new" ("100+ new" at the cap, R-7), the counter appears only while paused with pending rows. While disconnected the pause button is disabled. Icon and text together; 44 px below 75rem (T-1). The bar stays on one line at 820 px and wraps cleanly at 375 px. |
| R-9 | C | The space key toggles pause while focus is not in a form field or on a button. |

### 4.4 Touch and Interaction

| ID | Prio | Requirement |
| --- | --- | --- |
| T-1 | M | Below 75rem (phone and tablet, including both iPad viewports) all interactive elements have a hit area of at least 44 × 44 CSS px. As in TasmoFleet the size comes from the tokens `--ctl`, `--ctl-sm`, `--ctl-lg` (34/32/40 px on desktop, 44 px in this range), never from a literal; a control drawn smaller (top-bar entries, crumb links) takes the target from the token with a compensating negative margin, so the layout does not move. Deviation from TasmoFleet, which raises them only below 45rem (D-8). |
| T-2 | M | No information exclusively in `title` or on hover (fixes G-8). The "No sign-in" explanation is visible text in the menu (S-5). |
| T-3 | M | Hover effects are wrapped in `@media (hover: hover)`. |
| T-4 | S | Sign out is the last entry of the user menu (and of the drawer foot and the account sheet, S-6a), separated by a rule; it needs no confirmation dialog. |

### 4.5 Themes and Accessibility

| ID | Prio | Requirement |
| --- | --- | --- |
| A-1 | M | Without a stored choice (Auto), the theme follows `prefers-color-scheme` (fixes G-2). |
| A-2 | M | The theme is set before first paint by a small inline or blocking script in `<head>`, compatible with the CSP (hash or nonce) (fixes G-3). |
| A-3 | M | Contrast as in TasmoFleet at the reference commit (`design-system.md`, `design-references.md` rows 26–50), in both themes: text, also inside badges, buttons and the status bar, at least 4.5:1 (3:1 for 24 px or 18.66 px bold and larger, WCAG 1.4.3); control boundaries (inputs, selects, secondary buttons, segmented control: `--control-border` on surface, bg and surface-2), fills that mark a state without text (emphasised Resume button of R-8) and the focus indicator at least 3:1 against what is next to them (WCAG 1.4.11); card and panel edges, badge outlines and a status dot that repeats the word next to it are not required (D-16). As in TasmoFleet, the checked segment of the theme control keeps the `surface-3` fill (its frame is measured; the choice is also `aria-pressed` and, for Auto, a line of text) and the user menu button keeps its hairline (avatar, name and caret identify it); the test report lists both. Inactive controls (disabled) are exempt, as WCAG exempts them (fixes G-21 together with section 7). |
| A-4 | M | Visible keyboard focus (`:focus-visible`) on all interactive elements; a focused element never hides under the sticky header (`scroll-padding-block-start: var(--header-h)`). |
| A-5 | M | The theme control is TasmoFleet's segmented control Light / Dark / Auto (`role="group"`, `aria-label="Theme"`, buttons with `aria-pressed`) in the user menu (and in the account sheet and the drawer foot, S-6a) (D-5). A choice applies at once and is stored in `localStorage` (`phylax-syslog-theme`); Auto removes the key. Under it, while Auto is set: "Auto follows your system". |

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
| F-3 | M | No new runtime dependency besides HTMX. The viewer's own scripts (`app.js`, `theme.js` and any later ones; not htmx) stay below 50 KB uncompressed, comments included. Static files are served with a versioned URL and cached for a year, so a browser loads them once per release (D-17). |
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

- Stack stays: Go, templ, HTMX (`hx-boost`), SSE, plain CSS, small vanilla JS in `app.js` (menu, drawer and theme may be small separate files, as in TasmoFleet).
- Backend interfaces, routes (except the base path prefix), database access and the service stay unchanged.
- The CSP in `securityHeaders` stays strict; inline script for A-2 only with hash or nonce.
- CSS may be split into modules (tokens, layout, components, responsive) if it stays one served file or a few files without a build step. File names are not prescribed.
- Both projects are AGPL-3.0; shell markup and CSS may be ported from TasmoFleet with a source note in the file header.
- Every change keeps `go test ./...` and the existing Playwright flows green.

## 7. Testing

### 7.1 Playwright

- Projects for the viewports of section 3, each in light and dark (`colorScheme`); the phone project runs the shell flows and snapshots only.
- Add a WebKit project for the two iPad viewports (`hasTouch: true`, `isMobile: false`).
- Visual snapshots for overview, messages, message detail, hosts, live and sign-in in every project; the top bar at 820 and 1180 px, the navigation row at 375 px (drawer and account sheet open instead, once S-6a is implemented), the user menu open at 1920 px.
- The secondary line (M-4) and the inline expansion (M-5) are covered by visual snapshots at 820 and 1180 px.
- The live bar (R-8) in both states, running and paused, is covered by visual snapshots at 1180, 820 and 375 px; sign-in and access denied (S-12) in every project.
- New flows:
  - top bar: every page reachable, the current entry has `aria-current="page"`, no line wrap at 45rem (720 px) and at every reference viewport;
  - no sidebar element in the DOM (`aside.sidebar`) on any page;
  - user menu: opens by click and by Enter, closes on Escape and on a click outside; "No sign-in" variant shows its explanation as text;
  - phone (S-6): every page reachable from the navigation row at 375 px, the current entry visible without scrolling;
  - phone (S-6a, once implemented): drawer opens from the burger, focus moves into it, Escape and the close button close it and return focus; account sheet opens from the avatar;
  - skip link: first Tab stop, Enter moves focus to `#main`;
  - live stream recovers after `page.goBack()`/`goForward()` (bfcache) and after simulated `visibilitychange`;
  - "Reconnect" button after the stream was closed by the server;
  - theme follows `prefers-color-scheme` without stored choice, no flash (screenshot at `domcontentloaded`);
  - theme control: Light, Dark and Auto each apply at once, `aria-pressed` follows, the choice survives navigation, Auto removes the stored key;
  - inline expansion in the live view opens, closes and stays open while new rows arrive;
  - live pause (R-8): Pause → state "Paused", button "Resume" with `aria-pressed="true"`, new rows counted on the left and not inserted, right counter unchanged; Resume → pending rows inserted without duplicates, state "Live"; more than `data-live-max` while paused shows "100+ new";
  - sign-in and access denied (S-12): card centred in `main` (within a few px) and fully visible at 1920, 1180, 820 and 375 px;
  - hosts (M-7): a click on a device name opens the message list filtered by that host; sorting by DEVICE NAME still works;
  - all interactive elements ≥ 44 × 44 px at 375, 820 and 1180 px (automated bounding box check);
  - no horizontal scrollbar on `document.scrollingElement` at all reference viewports;
  - base path: full sign-in, navigation, filter and live flow under `/syslog/` behind a minimal proxy in the e2e setup;
  - contrast (A-3, #148), at 1180 and 375 px in both themes, measured with the helpers ported from TasmoFleet's `e2e/support/contrast.ts` (every visible text run, ancestor opacity included): all pages of the visual list plus sign-in, access denied, the delete-host dialog, drawer and account sheet; the live view in Live, Paused with pending rows, Connecting (Reconnecting is drawn the same way, only its dot differs), Disconnected and with an expanded row; `/messages` with one message per severity level 0–7; boundaries of secondary buttons, filter inputs and the segmented control and the focus ring against the computed background behind them. axe-core `color-contrast` stays as a second net and fails on `incomplete` results the own measurement does not cover;
  - no console errors in any flow.

### 7.2 Go Tests

- URL helper and base path normalisation (P-1, P-2).
- Cookie paths (P-3) and start-up check (P-4).
- `/healthz` under both paths (P-6).
- Stylesheet guard: no `px` media query outside section 3.1 (as TasmoFleet's `TestMediaQueriesUseTheBreakpointList`).
- Shell: the navigation model lists five entries in the order of S-2 and marks exactly one as current per page; breadcrumbs only on the pages of S-7.
- Contrast of token pairs (as TasmoFleet's `TestAAContrastOfStatePairs`): light and dark tokens read from `app.css`, the pairs of A-3 including `.sev-0` to `.sev-7`, primary, secondary and emphasised buttons and `--control-border`, so a token change fails before a browser runs.

## 8. Acceptance Criteria

The refinement is complete when:

1. All **M** requirements are implemented.
2. All Playwright projects of section 7.1 pass, including the new flows.
3. At every reference viewport: no horizontal page scroll, no clipped control, top bar on one line.
4. All interactive elements pass the 44 px check at 375, 820 and 1180 px.
5. The contrast checks of section 7 (browser and Go, A-3) pass in both themes; the measured pairs are listed in the test report, one row per pair, light and dark, as TasmoFleet's `design-references.md`.
6. The live view recovers within 5 s after bfcache restore, tab switch and server restart without duplicates or gaps (checked by message ids).
7. The full flow works under `BASE_PATH=/syslog` behind Nginx Proxy Manager with Keycloak.
8. Performance targets F-1 and F-2 are met on the reference host.
9. No new browser console errors; `go test ./...` passes.
10. Side-by-side screenshots of the viewer and TasmoFleet (reference commit) at 1366 px show the same shell (top bar, user menu, status bar); at 375 px the same only if S-6a is implemented.

## 9. Decisions

| ID | Question | Decision |
| --- | --- | --- |
| D-1 | Sidebar between 681 and 1180 px | ~~Icon rail of about 64 px~~ – superseded by D-7 |
| D-2 | Sorting and adjustable column widths | Not in this release; keyset paging by `id` and the fixed schema make other sort orders expensive (M-8) |
| D-3 | Facility and tag on iPad portrait | Secondary line below the message (M-4) |
| D-4 | Long messages in the list | Inline expansion on tap in the live view; detail page only in the message list (M-5, M-5a) |
| D-5 | Theme control | Revised: TasmoFleet's segmented Light / Dark / Auto in the user menu instead of a cycling button (A-5) |
| D-6 | Base path in the same release | Yes, as separate work package 3a (section 4.6) |
| D-7 | App shell | adopt the TasmoFleet design v2 shell – top bar, user menu, phone header with drawer – and remove the sidebar (S-1 to S-11) |
| D-8 | Touch targets on iPad | keep 44 px below 75rem (T-1), a deliberate deviation from TasmoFleet (44 px only below 45rem), because both iPad viewports are reference devices of this release |
| D-9 | Collapsible sidebar | not implemented; the full-width top-bar shell gives the tables more room than a collapsed rail would, and TasmoFleet has no such toggle |
| D-10 | How closely to follow TasmoFleet | pin one reference commit (section 1.2); adopt later changes deliberately through a new version of this document, not continuously |
| D-11 | Phone shell | must = scrolling navigation row without JavaScript (S-6); TasmoFleet's phone header, drawer and account sheet are should (S-6a), without the `/nav` fallback page; phones only have to remain usable (section 1.1) |
| D-12 | Message tables on phones | Stacked block per message below 45rem (M-4a); the date is left out on the first line because the list is newest first and the detail page shows it. |
| D-13 | Style of the pause button | One primary button per region (the main action of a form, e.g. *Apply* in the filter panel); a toggle for the state of the view is secondary. Visibility comes from placement next to the state it controls and from a clear paused state, not from the button style. While paused, *Resume* may be emphasised, because it is then the next action and *Apply* is in another region (R-8). |
| D-14 | Message counters in the live bar | Split by meaning: the pending counter belongs to the pause and sits on the left next to the state; the number of rows shown is table information and stays right-aligned (R-8). |
| D-15 | Device name in the hosts table | Linked to the same target as the host; the filter stays on the hostname, the device name is a lookup only and no filter field (M-7). |
| D-16 | Contrast rules and method | Same thresholds and same scope as TasmoFleet (A-3): the badge borders required in v0.5 are dropped, because the badge carries its level as text on a fill and an outline identifies no component (TasmoFleet row 45); control boundaries, state fills and the focus ring are required instead. Measured with TasmoFleet's helper, not with axe-core alone. |
| D-17 | Script size (F-3) | The requirement changes, not the code. The limit applies to the viewer's own scripts, not to htmx, and to the source as served, comments included: no build step, no minification, no removing of comments to meet a number. The 80 KB of v0.4 were set just above the size at that time (76 KB) without a measured basis; the shell, drawer, theme and live recovery of v0.5 brought the total with htmx to 84 KB (own scripts 32 KB). What counts on the iPad is the first load after a release, which versioned URLs and the one-year cache already limit. TasmoFleet works the same way: commented scripts, no compression, hashed URLs cached as immutable. Compressing the responses (gzip) stays possible later, in the viewer or at the proxy. |
| D-18 | Width cap of the content (S-8) | 2400 px instead of TasmoFleet's 1640 px, for all pages, a deliberate deviation. The viewer is a tool for reading log lines; on *Live* and *Messages* the message column is the bottleneck, and at 1920 px the 1640 px cap left about 140 px empty on each side while most messages were cut off. One width for all pages, because the top bar uses the same container and a per-page width would move brand and navigation between pages. The gutters (`--page-pad`) stay as in TasmoFleet. |

## 10. Phases

| Phase | Content | Deliverable |
| --- | --- | --- |
| 1 | Verify section 2 against the code at the start of the work | ✅ done 6 December 2026: section 2 updated |
| 2 | Mockups or screenshots for 375, 820, 1180 and 1920 px (top bar, user menu, drawer, message list, live view), next to TasmoFleet | ✅ mockups in `docs/design/mockups/responsive-v0.5/`, approved 6 December 2026 |
| 3a | Base path (section 4.6) with Go and e2e tests | ✅ merged before v0.5 |
| 3b | Live view robustness (section 4.3) | ✅ merged (#141) |
| 3c | App shell and navigation (section 4.1, without S-6a) | ✅ merged (#139) |
| 3e | Phone shell S-6a (optional, after 3c) | merged PR |
| 3d | Tables, touch, themes (sections 4.2, 4.4, 4.5) | ✅ merged (#140) |
| 4 | Playwright projects and new flows (section 7), validation against section 8 | test report in `docs/`, updated screenshots |
| 5 | v0.6 findings: S-12 (#143), M-7 device name (#144), R-8 live bar (#145), contrast checks A-3 (#148); independent of each other, built on 3b to 3d; #148 measures the elements of #143 to #145 once they are merged | one merged PR per issue, new flows of section 7.1 |

3a, 3b and 3c are independent and can be reviewed separately; 3d and 3e build on 3c (tokens, breakpoints, menu components).

## 11. Notes for AI-assisted Implementation

- Read [viewer-design-v0.2.md](../design/viewer-design-v0.2.md), this document and TasmoFleet's `docs/spec/design-system.md` at the reference version (`git show v0.66.0:docs/spec/design-system.md`, sections named in 4.1) before changing code; do not read TasmoFleet's current `main` as the requirement.
- Work one phase per branch; present the plan for a phase before making larger changes.
- The shell follows TasmoFleet's `internal/web/ui/shell.templ` at the reference commit and the matching blocks of `internal/web/static/app.css` (`.tb-*`, `.ph`, `.dr`, `.usermenu`, `.seg`, `.skip`, `--header-h`); port what the viewer needs and leave out what it has no counterpart for (section 1.1). TasmoFleet's Go packages are not imported.
- Keep changes inside `viewer/` and `docs/`.
