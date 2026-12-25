# Phylax Syslog Viewer – Responsive Web GUI v0.6: Contrast Report

**Requirement:** A-3, acceptance criterion 5 of [responsive-web-gui.md](responsive-web-gui.md) (v0.6) (issue #148, D-16)
**Date:** 6 December 2026, revised 15 December 2026 (section 6)
**Tested:** branch `development` at `094a351` (v0.6 issues #143 to #145 merged) plus branch `feat/viewer-contrast-checks`; after the revision again at `9119654` (PRs #207 to #211 merged)
**Environment:** Go 1.26, Playwright 1.56.1 with Google Chrome, fixture database of the e2e setup, time zone UTC
**Result:** criterion 5 met – browser and Go checks pass in both themes, locally and in CI, after the fixes of sections 3 and 6.3; three deviations from WCAG 1.4.11 taken over from TasmoFleet (section 4). Since the alignment with TasmoFleet 0.60.0 (section 6) every text pair is 6.49:1 or more.

---

## 1. Method

As TasmoFleet at the reference commit `7431709` (`design-system.md`, `design-references.md` rows 26–50, `e2e/support/contrast.ts`):

| Check | Where | What it measures |
| --- | --- | --- |
| Text | `viewer/e2e/wcag-contrast.spec.js` with `viewer/e2e/contrast.js` (`textRuns`, `lowContrast`, ported from TasmoFleet) | every visible text node as painted: its colour and the stack of backgrounds behind it, ancestor opacity included; 4.5:1, 3:1 from 24 px or 18.66 px bold; controls that cannot act are exempt |
| Boundaries | same spec, `boundaries` | every visible button, input, select, summary, `a.button` and segmented control that draws a border or a fill of its own: the stronger of border and fill against the ground around it, 3:1 |
| Focus ring | same spec, `focusRings` | every Tab stop of sign-in, overview, messages, live, hosts, service and message detail: outline colour against the ground it is drawn on (outside for a positive offset, on the control for a negative one), 3:1; a stop without a ring fails; chart links (SVG) by the stroke of their hit area |
| Token pairs | `viewer/internal/web/contrast_test.go` (`TestContrastOfTokenPairs`) | the pairs of section 2 from the light and dark tokens of `app.css`, so a token change fails before a browser runs |
| Chart bars | `viewer/internal/web/contrast_test.go` (`TestCountsOnlyBarContrast`) | the bar colours of the daily chart (`--chart-other`, `--warn`, `--bad`) at the opacity of counts-only days against the card, 3:1 |
| Token values | `viewer/internal/web/tokens_test.go` (`TestColourTokensMatchTasmoFleet`) | every colour token, light and dark, against the TasmoFleet 0.60.0 values; not a contrast check, but it keeps the measured palette the reference palette |
| Second net | `viewer/e2e/responsive.spec.js` (axe-core `color-contrast`) | violations fail as before; a node axe cannot decide (`incomplete`) fails if it holds no text of its own, because only then the own measurement does not cover it |

Coverage of the browser checks, in light and dark at 1180 and 375 px:

- sign-in, access denied, overview, messages, the messages of one host with one message per severity level 0–7, message detail, hosts, service;
- the delete-host dialog; the user menu (1180 px), drawer and account sheet (375 px);
- the live view in Live, with an expanded row, Paused with held messages, Connecting and Disconnected. *Reconnecting…* is drawn like *Connecting…* (same text colour in `.live-status`); only its dot is amber, and a dot next to a word needs no contrast (TasmoFleet row 50). The test cannot break an open stream from the browser, so it measures *Connecting…*.

## 2. Token Pairs

Output of `go test ./internal/web -run TestContrastTable -v` at `9119654` (no change to `app.css` since `d9c7912`); ratios light (L) and dark (D) in the order of the grounds. Values changed since 6 December are marked **bold** (see section 6).

| What | Pair | Measured | Needed |
| --- | --- | --- | --- |
| text | `--ink` on `--canvas`, `--surface`, `--surface-soft`, `--surface-3` | L 16.50, 17.99, 16.03, 14.64; D 15.37, 14.37, 13.37, 11.66 | 4.5:1 |
| secondary text, informational badge | `--muted` on `--canvas`, `--surface`, `--surface-soft`, `--surface-3` | **L 7.31, 7.98, 7.11, 6.49**; D 8.88, 8.30, 7.72, 6.74 | 4.5:1 |
| subtle text, debug badge, crumb separator | `--subtle` on `--canvas`, `--surface`, `--surface-soft` | **L 7.31, 7.98, 7.11; D 8.18, 7.65, 7.12** | 4.5:1 |
| links, accent text, notice badge | **`--accent-fg`** on `--canvas`, `--surface`, `--accent-soft` | **L 7.51, 8.20, 7.08; D 10.29, 9.62, 8.10** | 4.5:1 |
| primary button label | `--on-accent` on `--accent` | **L 7.75; D 7.60** | 4.5:1 |
| **delete button label** | **`--on-bad` on `--bad-solid`** | **L 7.05; D 7.02** | 4.5:1 |
| error badges (levels 0–3), errors | `--bad` on `--bad-soft`, `--surface` | **L 7.14, 8.13; D 7.16, 8.80** | 4.5:1 |
| warning badge, Resume, held count | `--warn` on `--warn-soft`, `--surface` | **L 7.07, 7.97; D 8.99, 11.26** | 4.5:1 |
| ok text | `--good` on `--surface` | **L 8.10; D 10.02** | 4.5:1 |
| control boundary | `--control-border` on `--surface`, `--canvas`, `--surface-soft` | L 3.51, 3.22, 3.13; D 3.69, 3.95, 3.44 | 3:1 |
| focus ring | `--accent` on `--canvas`, `--surface`, `--surface-soft` | **L 7.11, 7.75, 6.91; D 7.59, 7.10, 6.60** | 3:1 |
| emphasised Resume button edge | `--warn` on `--surface` | **L 7.97; D 11.26** | 3:1 |
| **daily bars, "other" part (not text)** | **`--chart-other` on `--surface`, `--canvas`** | **L 5.77, 5.29; D 6.47, 6.92** | 3:1 |

The daily bars for errors and warnings use the text colours `--bad` and `--warn` (their ratios on `--surface` are in the rows above), not the status-dot colours, so they keep 3:1 as graphics. Since 15 December every colour token equals TasmoFleet 0.60.0 (section 6), so the control boundary, the text pairs and the accent pairs match TasmoFleet's `design-references.md` rows.

## 3. Findings and Fixes

The axe-core run of v0.5 passed; the new checks found the following, all fixed on this branch:

| Finding | Before | Fix |
| --- | --- | --- |
| Secondary buttons (Reset, Older/Newer, Copy text/link, Pause, Sign out) had a hairline edge | `--line`, about 1.2–1.3:1 | `--control-border` (3.1–3.95:1), as TasmoFleet's outlined buttons |
| Hovered secondary button lost contrast | border `--line-strong`, 1.67:1 | hover keeps the border and changes the fill (`--surface-soft`) |
| Cancel in the delete dialog | `--line`, 1.27–1.29:1 | `--control-border` |
| Filter fields (inputs, selects) | `--line-strong`, about 1.6:1 | `--control-border` |
| Focus ring of filter fields and of the message text on the detail page | `--accent-line`, 1.27:1 | `--accent`, 2 px with 1 px offset (4.7:1 or more; 6.6:1 or more since section 6) |
| Crumb separator "/" | `--line-strong`, 1.53:1 | `--subtle` (5.29:1 or more; 7.11:1 or more since section 6) |
| Disabled pager buttons of the message list | look disabled without saying so | `aria-disabled="true"`, as on the detail page |

## 4. Deviations Taken Over from TasmoFleet

| Element | Measured | Why it stays (D-16) |
| --- | --- | --- |
| User menu button (`summary.um-btn`), hairline edge | `--line`, about 1.3:1 | TasmoFleet draws it with `--color-border` too; avatar, name and caret identify it, an outline is not needed to find it |
| Checked segment of the theme control (Light / Dark / Auto) | `--surface-3` on `--surface`, about 1.2:1 | TasmoFleet's "Selected" rule for segmented controls; the frame of the control is measured (`--control-border`), the choice is also `aria-pressed` and, for Auto, the visible line "Auto follows your system" |
| Filled delete button (`button.danger`) in the delete dialog, edge in dark | `--bad-solid` on the card, 2.54:1 (light 7.05:1) | TasmoFleet `design-references.md` row 35: the button is identified by its label (7.02:1, measured as text), so WCAG 1.4.11 does not apply to its edge (since 15 December, section 6.3) |
| Status dots (Live, Reconnecting, service and database in the status bar, host state) | not measured | TasmoFleet row 50: the dot repeats the word next to it |
| Card and panel edges, badge outlines | not measured | TasmoFleet row 45: they identify no component; badges carry their level as text on a fill |

If a later TasmoFleet version raises one of these, the viewer follows through a new version of the requirements (D-10).

## 5. How to Run

```bash
cd viewer && go test ./internal/web -run 'Contrast|ColourTokens' -v
cd viewer/e2e && npx playwright test --project=chromium wcag-contrast responsive
```

The contrast spec runs last in the `chromium` project (file name `wcag-contrast.spec.js`), because it adds the severity messages to the shared test database. CI runs it in the `viewer-e2e` job (`npm run test:e2e`, projects `chromium` and `base-path`). The visual regression baselines are a separate, manual check (`viewer/e2e/README.md`); this report does not depend on them.

## 6. Revision 15 December 2026: Colours Aligned with TasmoFleet 0.60.0

Reference, mapping and remaining viewer-only tokens: `docs/design/tasmofleet-reference.md`.

### 6.1 Text colours (branch `feature/viewer-tasmofleet-tokens`)

| Token | Before | Now | Effect |
| --- | --- | --- | --- |
| `--muted`, light | `#48535e` | `#47525d` (`--color-text-2`) | +0.1 on every ground, not visible |
| `--subtle`, light | `#5c6772` | `#47525d` (`--color-text-3`, as dark as text-2) | 5.14–5.77:1 → 7.11–7.98:1 |
| `--subtle`, dark | `#939da7` | `#a1abb5` (`--color-text-3`) | 6.02–6.92:1 → 7.12–8.18:1 |
| `--chart-other` (new, not text) | – (bars used `--subtle`) | light `#5c6772`, dark `#939da7` | the "other" part of the daily bars keeps its former tone |

In the same round, without effect on the ratios: dates and counts in the page font at weight 500, chart axis labels 12 px and chart axis and maximum in `--muted`, and the TasmoFleet phone type scale below 45rem.

### 6.2 Accent and state colours (#206, PR #207)

TasmoFleet splits text from fills; the viewer now does the same. TasmoFleet's `oklch()` values are converted to sRGB.

| Viewer token | TasmoFleet | Before (L / D) | Now (L / D) |
| --- | --- | --- | --- |
| `--accent` (fills, primary button, focus ring) | `--color-accent` | `#3569c8` / `#82aaff` | `#005496` / `#65a8eb` |
| `--accent-fg` (new: links, accent text) | `--color-accent-fg` | – (`--accent`) | `#005092` / `#8cc3fc` |
| `--accent-soft` | `--color-accent-bg` | `#edf3ff` / `#202d43` | `#e2f0ff` / `#12283e` |
| `--on-accent` | `--color-on-accent` | `#ffffff` / `#0d1013` | `#ffffff` / `#0b1015` |
| `--good` (text) | `--color-ok-fg` | `#27835d` / `#75c69d` | `#095c34` / `#72d699` |
| `--good-soft` | `--color-ok-bg` | `#eaf6ef` / `#1e342b` | `#ddf6e4` / `#0f2e1b` |
| `--warn` (text, chart bars) | `--color-warn-fg` | `#855a0f` / `#e2b55c` | `#774500` / `#f2c86c` |
| `--warn-soft` | `--color-warn-bg` | `#fbf3e2` / `#33291a` | `#fff0d0` / `#3a270b` |
| `--bad` (text, chart bars) | `--color-danger-fg` | `#a64b37` / `#f0ad9a` | `#9e1618` / `#ff9b93` |
| `--bad-soft` | `--color-danger-bg` | `#fae9e4` / `#30211d` | `#ffece9` / `#481b19` |
| `--good-mark`, `--warn-mark`, `--bad-mark` (new: status dots, delete warning edge) | `--color-ok`, `--color-warn`, `--color-danger` | – (text colours) | `#2ba162` / `#43c07a`, `#e4a339` / `#edb345`, `#d33b36` / `#f3625d` |
| `--bad-solid`, `--on-bad` (new: filled delete button) | `--color-danger-solid`, `--color-on-danger` | – (`--bad`, text `--surface`) | `#b21017` / `#aa2428`, `#ffffff` |

Effect: every state and accent text pair rose from 4.68–6.06:1 to 7.07:1 or more in light; in dark the accent ring went from 7.77 to 7.10:1 and the error text on the surface from 9.47 to 8.80:1, both far above the minimum.

### 6.3 Finding after the merge and fix

| Finding | Measured | Fix |
| --- | --- | --- |
| CI job `viewer-e2e` at `d9c7912` (#207): "delete dialog boundary: `button.danger` "Delete" 2.54:1, needs 3:1", dark theme at 1180 and 375 px | `--bad-solid` `#aa2428` on the dark card | Same value and same reasoning as TasmoFleet (`design-references.md` row 35); the browser check exempts the edge of `button.danger` like the other boundaries taken over (section 4). PR #208 (`08b8c8a`) |
| Prettier check failed on the exemption line of `wcag-contrast.spec.js` | line longer than the print width | Formatted with Prettier, PRs #210 and #211 (`99bf917`, `4848b13`); no change in behaviour |

### 6.4 Checks

All at `development` `9119654`, run `49506266740` of the *Test* workflow unless noted.

| Check | Where | Result |
| --- | --- | --- |
| Token pairs, chart bars, token values (`go test ./internal/web -run 'Contrast\|ColourTokens'`) | job `viewer` and local run | ✅ all pass |
| Formatting (Prettier, Go, ESLint for the test harness) | job `viewer` | ✅ pass |
| Browser checks text, boundaries, focus rings (`wcag-contrast.spec.js`, 12 tests: light and dark at 1180 and 375 px) | job `viewer-e2e`, project `chromium` | ✅ pass |
| axe-core `color-contrast` as second net (`responsive.spec.js`, 20 tests) | job `viewer-e2e`, project `chromium` | ✅ pass |
| Whole e2e suite (77 tests in 6 files, projects `chromium` and `base-path`) | job `viewer-e2e` | ✅ 77 passed |
| Earlier run at `d9c7912` (before the fix) | job `viewer-e2e` | ❌ 2 failed, fixed (section 6.3) |
| Visual baselines | PR #209 | ✅ rewritten; not part of this report |
