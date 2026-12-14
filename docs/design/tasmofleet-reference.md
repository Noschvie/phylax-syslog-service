# TasmoFleet as the design reference of the viewer

The Phylax Syslog Viewer follows the TasmoFleet design system: tokens, type, colours, shell, cards, tables, badges and buttons look and behave as in TasmoFleet. This file records which TasmoFleet version the viewer is aligned with and every **intentional** deviation. A difference from TasmoFleet that is not listed here is a bug.

| | |
| --- | --- |
| **Reference version** | TasmoFleet 0.60.0 ("Westerheversand") |
| **Sources** | [`docs/spec/design-system.md`](https://github.com/Noschvie/tasmofleet/blob/main/docs/spec/design-system.md), [`internal/web/static/app.css`](https://github.com/Noschvie/tasmofleet/blob/main/internal/web/static/app.css) |
| **Checked by** | `viewer/internal/web/typography_test.go` (type tokens, phone type scale, dates and counts), `viewer/internal/web/contrast_test.go` (contrast of the colour pairs) |

## Sections the viewer follows

| TasmoFleet section (`design-system.md`) | In the viewer |
| --- | --- |
| Tokens | Neutrals, accent and state colours in `:root` and `[data-theme="dark"]` of `app.css` |
| Type | Type tokens, phone type scale below 45rem, weights 400/500/600 |
| Spacing, shape and layout | Radius, card padding, shell (top bar, page container) |
| Buttons, Badges, Cards and key/value rows | Buttons, read-only badge, severity badges, status cards, field lists |
| Data tables, Chips and tags | Message, live and hosts tables, tag chips |
| Usage rules: "a device name, a date and a count are never mono: they are `500` in the page font" | Dates and counts in the tables, charts, lists and dialogs |

## Decisions

| Date | Topic | TasmoFleet | Viewer | Decision |
| --- | --- | --- | --- | --- |
| 2026-12-14 | Dates and counts | page font, weight 500 | page font, weight 500 (#196 and follow-up) | aligned |
| 2026-12-14 | Secondary text colour, light | `--color-text-2` `#47525d` | `--muted` `#47525d` (was `#48535e`) | aligned |
| 2026-12-14 | Lightest text colour | `--color-text-3` light `#47525d`, dark `#a1abb5` | `--subtle` light `#47525d`, dark `#a1abb5` (was `#5c6772` / `#939da7`) | aligned |
| 2026-12-14 | Phone type scale below 45rem | body, controls, card headings 17 px; `--fs-h2-lg`, `--fs-title-sm`, `--fs-word` 20 px; `--fs-h2-sm`, `--fs-meta` 15 px; `--fs-small` 13 px; `--fs-badge` 12 px | same | aligned |

## Intentional deviations

| Topic | TasmoFleet | Viewer | Reason |
| --- | --- | --- | --- |
| Page container width | 1640 px | 2400 px (`--container`) | Message tables need the width on large screens (D-18, #156) |
| Colour of the "other" part of the daily bars | no chart | `--chart-other` light `#5c6772`, dark `#939da7` | Not text; keeps the bars lighter than the text colour `--subtle` |
| Status bar detail | no status bar detail with counts | weight 400 | The detail of the database segment stays like the rest of the status bar |
| Live pending counter | – | page font, weight 600, warning colour | The counter is the next action of the paused live view (R-8, D-13) |
| Charts, live view, retention marker | no counterpart | own components | Viewer features; they use the TasmoFleet tokens |

## Working with this reference

**Issues** that refer to TasmoFleet quote the rule with its concrete values (font, weight, size, colour, spacing) and name the section of `design-system.md` and the TasmoFleet version. "Like TasmoFleet" alone is not enough: #196 lost the weight 500 that way.

**Pull requests** that change the look of the viewer:

- [ ] TasmoFleet reference checked: section …, version …
- [ ] Deviations added to or removed from this file
- [ ] Visual baselines written in the pinned container (`viewer/e2e/README.md`)

**Reviews** compare the changed rules against `design-system.md` and `app.css` of the reference version, not only against the issue.

**Raising the reference version:** go through TasmoFleet's CHANGELOG for UI changes since the previous version, align the viewer or add a deviation, and update the version above and the values in the tests.
