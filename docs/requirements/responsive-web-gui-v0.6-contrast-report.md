# Phylax Syslog Viewer – Responsive Web GUI v0.6: Contrast Report

**Requirement:** A-3, acceptance criterion 5 of [responsive-web-gui-v0.6.md](responsive-web-gui-v0.6.md) (issue #148, D-16)
**Date:** 6 December 2026
**Tested:** branch `development` at `094a351` (v0.6 issues #143 to #145 merged) plus branch `feat/viewer-contrast-checks`
**Environment:** Go 1.26, Playwright 1.56.1 with Google Chrome, fixture database of the e2e setup, time zone UTC
**Result:** criterion 5 met – browser and Go checks pass in both themes after the fixes of section 3; two deviations from WCAG 1.4.11 taken over from TasmoFleet (section 4)

---

## 1. Method

As TasmoFleet at the reference commit `7431709` (`design-system.md`, `design-references.md` rows 26–50, `e2e/support/contrast.ts`):

| Check | Where | What it measures |
| --- | --- | --- |
| Text | `viewer/e2e/wcag-contrast.spec.js` with `viewer/e2e/contrast.js` (`textRuns`, `lowContrast`, ported from TasmoFleet) | every visible text node as painted: its colour and the stack of backgrounds behind it, ancestor opacity included; 4.5:1, 3:1 from 24 px or 18.66 px bold; controls that cannot act are exempt |
| Boundaries | same spec, `boundaries` | every visible button, input, select, summary, `a.button` and segmented control that draws a border or a fill of its own: the stronger of border and fill against the ground around it, 3:1 |
| Focus ring | same spec, `focusRings` | every Tab stop of sign-in, overview, messages, live, hosts, service and message detail: outline colour against the ground it is drawn on (outside for a positive offset, on the control for a negative one), 3:1; a stop without a ring fails; chart links (SVG) by the stroke of their hit area |
| Token pairs | `viewer/internal/web/contrast_test.go` (`TestContrastOfTokenPairs`) | the pairs of section 2 from the light and dark tokens of `app.css`, so a token change fails before a browser runs |
| Second net | `viewer/e2e/responsive.spec.js` (axe-core `color-contrast`) | violations fail as before; a node axe cannot decide (`incomplete`) fails if it holds no text of its own, because only then the own measurement does not cover it |

Coverage of the browser checks, in light and dark at 1180 and 375 px:

- sign-in, access denied, overview, messages, the messages of one host with one message per severity level 0–7, message detail, hosts, service;
- the delete-host dialog; the user menu (1180 px), drawer and account sheet (375 px);
- the live view in Live, with an expanded row, Paused with held messages, Connecting and Disconnected. *Reconnecting…* is drawn like *Connecting…* (same text colour in `.live-status`); only its dot is amber, and a dot next to a word needs no contrast (TasmoFleet row 50). The test cannot break an open stream from the browser, so it measures *Connecting…*.

## 2. Token Pairs

Output of `go test ./internal/web -run TestContrastTable -v`; ratios light (L) and dark (D) in the order of the grounds.

| What | Pair | Measured | Needed |
| --- | --- | --- | --- |
| text | `--ink` on `--canvas`, `--surface`, `--surface-soft`, `--surface-3` | L 16.50, 17.99, 16.03, 14.64; D 15.37, 14.37, 13.37, 11.66 | 4.5:1 |
| secondary text, informational badge | `--muted` on `--canvas`, `--surface`, `--surface-soft`, `--surface-3` | L 7.20, 7.85, 7.00, 6.39; D 8.88, 8.30, 7.72, 6.74 | 4.5:1 |
| subtle text, debug badge, crumb separator | `--subtle` on `--canvas`, `--surface`, `--surface-soft` | L 5.29, 5.77, 5.14; D 6.92, 6.47, 6.02 | 4.5:1 |
| links, accent text, notice badge | `--accent` on `--canvas`, `--surface`, `--accent-soft` | L 4.81, 5.24, 4.71; D 8.31, 7.77, 6.02 | 4.5:1 |
| primary button label | `--on-accent` on `--accent` | L 5.24; D 8.31 | 4.5:1 |
| error badges (levels 0–3), errors | `--bad` on `--bad-soft`, `--surface` | L 4.84, 5.70; D 8.19, 9.47 | 4.5:1 |
| warning badge, Resume, held count | `--warn` on `--warn-soft`, `--surface` | L 5.49, 6.06; D 7.47, 9.34 | 4.5:1 |
| ok text | `--good` on `--surface` | L 4.68; D 8.77 | 4.5:1 |
| control boundary | `--control-border` on `--surface`, `--canvas`, `--surface-soft` | L 3.51, 3.22, 3.13; D 3.69, 3.95, 3.44 | 3:1 |
| focus ring | `--accent` on `--canvas`, `--surface`, `--surface-soft` | L 4.81, 5.24, 4.67; D 8.31, 7.77, 7.23 | 3:1 |
| emphasised Resume button edge | `--warn` on `--surface` | L 6.06; D 9.34 | 3:1 |

The control boundary matches TasmoFleet's row 44 to the hundredth (same token values, S-10).

## 3. Findings and Fixes

The axe-core run of v0.5 passed; the new checks found the following, all fixed on this branch:

| Finding | Before | Fix |
| --- | --- | --- |
| Secondary buttons (Reset, Older/Newer, Copy text/link, Pause, Sign out) had a hairline edge | `--line`, about 1.2–1.3:1 | `--control-border` (3.1–3.95:1), as TasmoFleet's outlined buttons |
| Hovered secondary button lost contrast | border `--line-strong`, 1.67:1 | hover keeps the border and changes the fill (`--surface-soft`) |
| Cancel in the delete dialog | `--line`, 1.27–1.29:1 | `--control-border` |
| Filter fields (inputs, selects) | `--line-strong`, about 1.6:1 | `--control-border` |
| Focus ring of filter fields and of the message text on the detail page | `--accent-line`, 1.27:1 | `--accent`, 2 px with 1 px offset (4.7:1 or more) |
| Crumb separator "/" | `--line-strong`, 1.53:1 | `--subtle` (5.29:1 or more) |
| Disabled pager buttons of the message list | look disabled without saying so | `aria-disabled="true"`, as on the detail page |

## 4. Deviations Taken Over from TasmoFleet

| Element | Measured | Why it stays (D-16) |
| --- | --- | --- |
| User menu button (`summary.um-btn`), hairline edge | `--line`, about 1.3:1 | TasmoFleet draws it with `--color-border` too; avatar, name and caret identify it, an outline is not needed to find it |
| Checked segment of the theme control (Light / Dark / Auto) | `--surface-3` on `--surface`, about 1.2:1 | TasmoFleet's "Selected" rule for segmented controls; the frame of the control is measured (`--control-border`), the choice is also `aria-pressed` and, for Auto, the visible line "Auto follows your system" |
| Status dots (Live, Reconnecting, service and database in the status bar) | not measured | TasmoFleet row 50: the dot repeats the word next to it |
| Card and panel edges, badge outlines | not measured | TasmoFleet row 45: they identify no component; badges carry their level as text on a fill |

If a later TasmoFleet version raises one of these, the viewer follows through a new version of the requirements (D-10).

## 5. How to Run

```bash
cd viewer && go test ./internal/web -run 'Contrast' -v
cd viewer/e2e && npx playwright test --project=chromium wcag-contrast responsive
```

The contrast spec runs last in the `chromium` project (file name `wcag-contrast.spec.js`), because it adds the severity messages to the shared test database.
