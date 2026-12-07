# Phylax Syslog Viewer – Responsive Web GUI v0.5: Test Report

**Phase:** 4 (section 10 of [responsive-web-gui-v0.5.md](responsive-web-gui-v0.5.md))
**Date:** 6 December 2026
**Tested:** branch `development` at `2bb56c1` (phases 3a to 3e merged, PRs #139 to #142) plus this branch (`test/viewer-visual-baselines`)
**Environment:** Go 1.26.0, Playwright 1.56.1 with Google Chrome for Testing 158, fixture database of the e2e setup, time zone UTC
**Result:** accepted with open points – criteria 1 to 6 and 9 are met; 7, 8 and the visual baselines (part of 2) need the reference host or the pinned container (section 4)

---

## 1. Acceptance Criteria (Section 8)

| # | Criterion | Result | Evidence |
| --- | --- | --- | --- |
| 1 | All **M** requirements implemented | ✅ | Section 2; F-3 as reworded in v0.6 (D-17, section 3) |
| 2 | All Playwright projects of section 7.1 pass | ⚠️ | `chromium` 37/37 and `base-path` 5/5 pass; the seven `visual-*` projects (105 screenshots, including WebKit on both iPad viewports) are written but their baselines are not created yet (section 4) |
| 3 | No horizontal page scroll, no clipped control, top bar on one line | ✅ | `flows.spec.js`: *shell at 1920/1180/820/720/375 px*; `responsive.spec.js`: phone block layout |
| 4 | 44 px check at 820 and 1180 px | ✅ | `responsive.spec.js`: *touch targets of at least 44 px* at 820, 1180 and 375 px, every page |
| 5 | No contrast violations in either theme | ✅ | `responsive.spec.js`: axe-core rule `color-contrast` on six pages, light and dark, user menu open |
| 6 | Live view recovers within 5 s after bfcache restore, tab switch and server restart, no duplicates or gaps | ✅ / ⚠️ | `live-recovery.spec.js`: back/forward cache, `visibilitychange`, *Reconnect*, navigation away and back, each checking message ids; server restart: browser reconnect with `Last-Event-ID` after 3 s (`TestLiveStreamResumesFromLastEventID`), not run end to end |
| 7 | Full flow under `BASE_PATH=/syslog` behind Nginx Proxy Manager with Keycloak | ⚠️ | Behind the minimal proxy of the e2e setup with the Keycloak test double: `base-path.spec.js` 5/5; real NPM and Keycloak deferred (decision of 1 December 2026) |
| 8 | Performance targets F-1 and F-2 on the reference host | ⚠️ | F-2 met in Chromium on the test machine (section 3); F-1 and F-2 on `hadersdorf` not measured yet (section 5) |
| 9 | No new console errors; `go test ./...` passes | ✅ | Every flow test asserts an empty console (`watchConsole`); `go test ./...`, `go vet ./...` pass |

## 2. Must Requirements

| ID | Status | Evidence |
| --- | --- | --- |
| S-1 | ✅ | `TestTopBarListsThePagesInOrder` (no sidebar, sticky header), flow *shell: top bar, user menu, skip link and crumbs* |
| S-2 | ✅ | `TestTopBarListsThePagesInOrder` (five entries, order, one current) |
| S-3 | ✅ | no sub-navigation row in the layout |
| S-4 | ✅ | `TestUserMenuSignedIn`, flow *shell: …* (keyboard, Escape, click outside) |
| S-5 | ✅ | `TestUserMenuWithoutSignIn` (explanation as text) |
| S-6 | ✅ | flow *phone without JavaScript (S-6)*; with JavaScript S-6a replaces it |
| S-7 | ✅ | `TestCrumbsOnlyBelowTheTopLevel`, flow *shell: …* (back to the filtered list) |
| S-8 | ✅ | `--container: 1640px`, `--page-pad`; flows at 1920 px |
| S-9 | ✅ | `TestSkipLinkComesFirst`, flow *shell: …* |
| L-3 | ✅ | flows *shell at … px* (no horizontal page scroll on five pages, five widths) |
| L-4 | ✅ | `TestCrumbsOnlyBelowTheTopLevel`, existing filter flows |
| M-1 | ✅ | `messageHead` unchanged |
| M-2 | ✅ | whole message line, sideways table scroll (PR #111), `TestListPagesFitTheViewport` |
| M-3 | ✅ | `.sev-0`/`.sev-1` bold, text labels |
| M-4 | ✅ | `TestMessageRowSecondaryLine`, flow *secondary line on the iPad in portrait* |
| M-5, M-5a | ✅ | `TestMessageRowFullTextWithoutHover`, flow *a tap on the message shows the whole text and stays open* (Enter, Space, new rows above) |
| R-1 | ✅ | SSE design unchanged |
| R-2 | ✅ | flow *a page restored from the back/forward cache resumes after its newest row* |
| R-3 | ✅ | flow *the stream reopens when the tab becomes visible again* |
| R-4 | ✅ | flow *a refused stream shows Disconnected and Reconnect opens it again* |
| R-5 | ✅ | the five states in `app.js`; flows check *Live*, *Paused*, *Disconnected* |
| T-1 | ✅ | flow *touch targets of at least 44 px* (820, 1180, 375 px) |
| T-2 | ✅ | message text and No sign-in explanation without `title`; *last seen* date as text; database error links to `/healthz` (`TestStatusBarDatabaseErrorIsALink`) |
| T-3 | ✅ | every `:hover` rule inside `@media (hover: hover)` |
| A-1 | ✅ | flow *theme: Light, Dark and Auto …* (follows the system, also when it changes) |
| A-2 | ✅ | flow *the stored dark theme applies before app.js runs* (`theme.js`, blocking, no CSP change) |
| A-3 | ✅ | axe-core flows, light and dark |
| A-4 | ✅ | global `:focus-visible`, `scroll-padding` for the sticky header and the status bar |
| A-5 | ✅ | flow *theme: …*, `TestPhoneHeaderDrawerAndSheet` (control in menu, drawer and sheet) |
| P-1 to P-6 | ✅ | merged before v0.5; `base-path.spec.js`, Go tests of the base path |
| F-1 | ⚠️ | not measured on the reference host (section 5) |
| F-2 | ✅ / ⚠️ | met in Chromium on the test machine (section 3); reference host open |
| F-3 | ✅ | v0.6 wording (D-17): no new runtime dependency; own scripts 31.8 KB of 50 KB; versioned URLs, one-year cache (section 3) |
| D-12 / M-4a | ✅ | flow *one stacked block per message on a phone* |

Should requirements: S-6a (phone drawer, phase 3e), S-10, S-11 (not needed, the top bar fits at 720 px), L-5, M-6 (partly: the collapsed filter names the filters instead of counting them), M-7, R-6, R-7, T-4 are implemented.

## 3. Measurements

**F-2 – burst of 1,000 messages in 10 s** (`live-recovery.spec.js`, live view filtered to the burst host, Chromium on the test machine):

| Run | Longest task | Long tasks | Most rows in the table |
| --- | --- | --- | --- |
| 1 | 78 ms | 14 | 100 |
| 2 | 77 ms | 12 | 100 |

Limit: no task over 200 ms, at most `data-live-max` (100) rows. Met.

**F-3 – static JavaScript, uncompressed:**

| File | Before v0.5 (`c451514`) | Now |
| --- | ---: | ---: |
| `app.js` | 24.2 KB | 30.9 KB |
| `theme.js` | – | 0.9 KB |
| `htmx.min.js` | 52.2 KB | 52.2 KB |
| **Total** | **76.3 KB** | **84.0 KB** |

The viewer's own scripts are 31.8 KB. Counted together with htmx the total is 84 KB, 4 KB above the 80 KB that F-3 set in v0.5. Decision D-17 in [v0.6](responsive-web-gui-v0.6.md) limits the viewer's own scripts to 50 KB uncompressed, comments included, with htmx outside the limit: met, without a code change.

## 4. Visual Regression Tests

`visual.spec.js` now runs in seven projects: `visual-desktop` (1920 × 1080), `visual-laptop` (1366 × 768), `visual-ipad-landscape` (1180 × 820), `visual-ipad-portrait` (820 × 1180), `visual-phone` (375 × 812) in Chromium, and `visual-ipad-landscape-webkit`, `visual-ipad-portrait-webkit` in WebKit with touch. Each takes overview, messages, message detail, live, service, hosts and the open menu (user menu, or the drawer on the phone) in light and dark, plus the sign-in page: 105 screenshots, about 6 MB.

A trial run of the five Chromium projects outside the container passed and the screenshots were reviewed; they are not committed, because the baselines must come from the pinned container (`viewer/e2e/Dockerfile`). Building it needs Docker Hub and `mcr.microsoft.com`, which were not reachable from the test machine on 6 December 2026. Once they are, the baselines are created as described in `viewer/e2e/README.md` and committed to this branch; that also closes #119.

## 5. Open Points

| Point | What is needed |
| --- | --- |
| Visual baselines (criterion 2, #119) | Run the pinned container with `--update-snapshots`, review, commit (section 4) |
| Real NPM and Keycloak (criterion 7) | Deferred; runbook `oidc-runbook-phylax-syslog-viewer` |
| F-1 and F-2 on `hadersdorf` (criterion 8) | With the production database: `curl -s -o /dev/null -w '%{time_total}\n' <VIEWER_URL>/messages` (target below 0.2 s), live latency with a test message (target 2 s), `docker stats phylax-syslog-viewer` (target below 50 MB) |
| Server restart (criterion 6) | Manual: open *Live*, restart the viewer container, check that *Reconnecting…* turns into *Live* within 5 s and new messages appear once |
| iPad in Safari | Manual: live view after switching apps and after locking the iPad; drawer and touch targets |

## 6. Decisions

- **F-3** (6 December 2026): the requirement was changed, not the code – D-17 in [responsive-web-gui-v0.6.md](responsive-web-gui-v0.6.md). Removing comments or adding a minification step was rejected; TasmoFleet also ships commented scripts and relies on versioned, cached URLs.
