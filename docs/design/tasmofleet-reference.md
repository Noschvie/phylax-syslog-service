# TasmoFleet as the design reference of the viewer

The Phylax Syslog Viewer follows the TasmoFleet design system: tokens, type, colours, shell, cards, tables, badges and buttons look and behave as in TasmoFleet. This file records which TasmoFleet version the viewer is aligned with and every **intentional** deviation. A difference from TasmoFleet that is not listed here is a bug; known ones without a decision are listed under *Open differences*.

| | |
| --- | --- |
| **Reference version** | TasmoFleet 0.66.0 ("Macquarie"), tag `v0.66.0`; also named in [responsive-web-gui.md](../requirements/responsive-web-gui.md), section 1.2 |
| **Sources** | [`docs/spec/design-system.md`](https://github.com/hellwand/tasmofleet/blob/v0.66.0/docs/spec/design-system.md), [`internal/web/static/app.css`](https://github.com/hellwand/tasmofleet/blob/v0.66.0/internal/web/static/app.css) |
| **Checked by** | `viewer/internal/web/tokens_test.go` (every colour token, light and dark), `viewer/internal/web/typography_test.go` (type tokens, phone type scale, dates and counts), `viewer/internal/web/contrast_test.go` (contrast of the colour pairs) |

## Sections the viewer follows

| TasmoFleet section (`design-system.md`) | In the viewer |
| --- | --- |
| Tokens | Neutrals, accent and state colours in `:root` and `[data-theme="dark"]` of `app.css`; mapping below |
| Type | Type tokens, phone type scale below 45rem, weights 400/500/600 |
| Spacing, shape and layout | Radius, card padding, shell (top bar, page container) |
| Buttons, Badges, Cards and key/value rows | Buttons, read-only badge, severity badges, status cards, field lists |
| Data tables, Chips and tags | Message, live and hosts tables, tag chips |
| Usage rules: "a device name, a date and a count are never mono: they are `500` in the page font" | Dates and counts in the tables, charts, lists and dialogs |

## Colour mapping

The viewer keeps its own token names. `tokens_test.go` holds the TasmoFleet values verbatim (`oklch()` included), converts them to sRGB and compares them with `app.css`: hex values exactly, converted `oklch()` values within one step per channel. A colour token that is neither mapped nor listed under *Intentional deviations* fails the test.

| Viewer | TasmoFleet | Used for |
| --- | --- | --- |
| `--canvas`, `--surface`, `--surface-soft`, `--surface-3` | `--color-bg`, `--color-surface`, `--color-surface-2`, `--color-surface-3` | grounds |
| `--line`, `--line-strong`, `--control-border` | `--color-border`, `--color-border-strong`, `--color-control-border` | edges |
| `--ink`, `--muted`, `--subtle` | `--color-text`, `--color-text-2`, `--color-text-3` | text |
| `--accent` | `--color-accent` | fills, primary button, focus ring, hourly bars, brand mark |
| `--accent-fg` | `--color-accent-fg` | links and accent text |
| `--accent-soft`, `--on-accent` | `--color-accent-bg`, `--color-on-accent` | accent grounds, text on an accent fill |
| `--good`, `--warn`, `--bad` | `--color-ok-fg`, `--color-warn-fg`, `--color-danger-fg` | state text, badge text, edges of emphasised controls, bars of the daily chart |
| `--good-soft`, `--warn-soft`, `--bad-soft` | `--color-ok-bg`, `--color-warn-bg`, `--color-danger-bg` | badge and notice grounds |
| `--good-mark`, `--warn-mark`, `--bad-mark` | `--color-ok`, `--color-warn`, `--color-danger` | status dots, the edge of the delete warning |
| `--bad-solid`, `--on-bad` | `--color-danger-solid`, `--color-on-danger` | filled delete button |

The bars of the daily chart use the text colours (`--warn`, `--bad`), not the marks: a chart is a graphic that carries data and needs 3:1 against the card (WCAG 1.4.11), which `--warn-mark` does not reach in light. TasmoFleet has no chart.

## Decisions

| Date | Topic | TasmoFleet | Viewer | Decision |
| --- | --- | --- | --- | --- |
| 2026-12-14 | Dates and counts | page font, weight 500 | page font, weight 500 (#196 and follow-up) | aligned |
| 2026-12-14 | Secondary text colour, light | `--color-text-2` `#47525d` | `--muted` `#47525d` (was `#48535e`) | aligned |
| 2026-12-14 | Lightest text colour | `--color-text-3` light `#47525d`, dark `#a1abb5` | `--subtle` light `#47525d`, dark `#a1abb5` (was `#5c6772` / `#939da7`) | aligned |
| 2026-12-15 | Accent and state colours | `--color-accent*`, `--color-ok*`, `--color-warn*`, `--color-danger*` (oklch) | taken over, text and fill split as in TasmoFleet (was one viewer palette: `--accent` `#3569c8`, `--good` `#27835d`, `--warn` `#855a0f`, `--bad` `#a64b37`) | aligned (#206) |
| 2026-12-15 | Text on accent, dark | `--color-on-accent` `#0b1015` | same (was `#0d1013`) | aligned (#206) |
| 2026-12-14 | Phone type scale below 45rem | body, controls, card headings 17 px; `--fs-h2-lg`, `--fs-title-sm`, `--fs-word` 20 px; `--fs-h2-sm`, `--fs-meta` 15 px; `--fs-small` 13 px; `--fs-badge` 12 px | same | aligned |
| 2026-12-25 | Reference version 0.60.0 → 0.66.0 | design tokens, `shell.templ`, `design-references.md` and `contrast.ts` unchanged; the UI changes concern locations, bulk edit, policy checks and backups | no counterpart in the viewer, nothing to adopt | reference raised |

## Open differences

Found when the reference was raised to 0.66.0; they exist since TasmoFleet 0.59 and are neither adopted nor decided as deviations. Adopting them (#232) changes the visual baselines.

| Topic | TasmoFleet | Viewer |
| --- | --- | --- |
| Body line height | `--lh-body` 1.5 (0.59.1) | `--lh-body` 1.45 |
| Heading line height | `--lh-tight` 1.3 (0.59.1) | `h1` 1.2, `h2` inherits 1.45 |
| Space between buttons | `--gap-btn` 12 px (0.59.0) | 8 px in `.filter-actions`, `.pager-links` and `.toolbar-actions` |
| Focus ring inside a control or a clipping container | 3 px wide, offset -3 px (0.59.0) | 2 px wide, offset -2 px |
| Focus ring of text fields | inside, 3 px wide, offset -3 px | outside, 2 px wide, offset 1 px |

## Intentional deviations

| Topic | TasmoFleet | Viewer | Reason |
| --- | --- | --- | --- |
| Page container width | 1640 px | 2400 px (`--container`) | Message tables need the width on large screens (D-18, #156) |
| Colour of the "other" part of the daily bars | no chart | `--chart-other` light `#5c6772`, dark `#939da7` | Not text; keeps the bars lighter than the text colour `--subtle` |
| Edge of the notice badge (severity 5) | no edge colour of its own | `--accent-line` light `#d8e5ff`, dark `#2e4262` | Severity badges carry an edge, so the levels stay apart from the ground in both themes |
| Edge of the error badges (severity 0–3) and of error notices | no edge colour of its own | `--bad-line` light `#e7b6a9`, dark `#62392e` | as above |
| Status bar detail | no status bar detail with counts | weight 400 | The detail of the database segment stays like the rest of the status bar |
| Live pending counter | – | page font, weight 600, warning colour | The counter is the next action of the paused live view (R-8, D-13) |
| Charts, live view, retention marker | no counterpart | own components | Viewer features; they use the TasmoFleet tokens |

## Working with this reference

**Issues** that refer to TasmoFleet quote the rule with its concrete values (font, weight, size, colour, spacing) and name the section of `design-system.md` and the TasmoFleet version. "Like TasmoFleet" alone is not enough: #196 lost the weight 500 that way.

**Pull requests** that change the look of the viewer name the checked section of `design-system.md` and the TasmoFleet version, add or remove deviations in this file, and write the visual baselines in the pinned container (`viewer/e2e/README.md`).

**Reviews** compare the changed rules against `design-system.md` and `app.css` of the reference version, not only against the issue.

**Raising the reference version:** go through TasmoFleet's CHANGELOG for UI changes since the previous version, align the viewer or add a deviation, and update the version above and in `responsive-web-gui.md` (section 1.2), the colour table in `tokens_test.go` and the type tokens in `typography_test.go`.
