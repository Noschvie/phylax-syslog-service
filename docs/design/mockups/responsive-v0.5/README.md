# Mockups – Responsive Web GUI v0.5 (phase 2)

Static mockups of the app shell and the list pages for [responsive-web-gui-v0.5.md](../../../requirements/archive/responsive-web-gui-v0.5.md), section 10, phase 2. They show the target next to today's viewer and next to TasmoFleet, the reference of the product family.

**Status:** approved (6 December 2026), D-12 accepted

## What They Are

- The content markup (page heading, filter panel, message table, pager, status bar) is copied from the viewer's templ templates at commit `c451514` and styled by the viewer's own `app.css`.
- `shell.css` adds the target shell, ported from TasmoFleet at commit `7431709` (`internal/web/ui/shell.templ`, `internal/web/static/app.css`), plus the table rules of M-4, M-4a and M-5. It is a mockup; phase 3c writes the real rules into `app.css`.
- The data is invented. Nothing here is served by the viewer.

| File | Content |
| --- | --- |
| `messages.html` | Messages page with the target shell |
| `live.html` | Live view; one row is expanded inline (M-5) |
| `menu.html` | Messages with the user menu open (S-4, A-5) |
| `menu-no-sign-in.html` | User menu without Keycloak (S-5): the explanation as text |
| `current-messages.html`, `current-live.html` | Today's shell (sidebar), for comparison |
| `tasmofleet-reference.html` | TasmoFleet's shell markup; `shoot.mjs` renders it with TasmoFleet's stylesheet |
| `build.mjs` | Writes the HTML files: `node build.mjs` |
| `shoot.mjs` | Writes `screenshots/`; usage in the file header |

## Screenshots

| Width | Target | Today | TasmoFleet |
| --- | --- | --- | --- |
| 1920 | [messages](screenshots/messages-1920-light.png), [live](screenshots/live-1920-light.png) | [messages](screenshots/current-messages-1920-light.png) | – |
| 1366 | [messages](screenshots/messages-1366-light.png), [menu](screenshots/menu-1366-light.png), [menu dark](screenshots/menu-1366-dark.png) | – | [menu open](screenshots/tasmofleet-ref-1366-light.png) |
| 1180 | [messages](screenshots/messages-1180-light.png), [dark](screenshots/messages-1180-dark.png), [live](screenshots/live-1180-light.png), [no sign-in](screenshots/menu-no-sign-in-1180-light.png) | [messages](screenshots/current-messages-1180-light.png) | – |
| 820 | [messages](screenshots/messages-820-light.png), [live](screenshots/live-820-light.png), [live dark](screenshots/live-820-dark.png) | [messages](screenshots/current-messages-820-light.png), [live](screenshots/current-live-820-light.png) | – |
| 720 | [messages](screenshots/messages-720-light.png) (S-11: top bar still on one line) | – | – |
| 375 | [messages](screenshots/messages-375-light.png), [menu](screenshots/menu-375-light.png) | [messages](screenshots/current-messages-375-light.png) | [header](screenshots/tasmofleet-ref-375-light.png) |

Below 1100 px the filter panel is shown collapsed, as `app.js` opens it by default.

## Findings

| # | Finding | Effect on the requirements |
| --- | --- | --- |
| 1 | The top bar fits on one line at every width from 720 px with all five entries and the first name. | S-11 (hide the first name) is not needed at the reference widths; keep it as a safeguard |
| 2 | At 820 px about 290 px of the message are visible without scrolling; today the message column starts at 948 px, outside the window, and needs sideways scrolling. Facility and tag move into the secondary line (M-4). | G-5 fixed by the shell and M-4 |
| 3 | Today's content is capped at 1200 px (G-15). With the 1640 px cap of S-8 the visible message column at 1920 px grows from about 410 to about 860 px. | S-8 |
| 4 | Today the message tables are unusable on a phone (G-14). The stacked block of M-4a shows time, host, severity and the start of the message. | D-12 accepted: M-4a |
| 5 | The inline expansion (M-5) fits the existing "whole line, sideways scroll" behaviour (PR #111): the expanded row wraps the text, the others stay one line. | none |
| 6 | With TasmoFleet's neutral colours (S-10) the viewer is slightly higher in contrast; the severity colours stay. | G-17, checked in phase 3d (A-3) |
| 7 | At 820 px the time column (date and time, about 200 px) is the widest fixed column. | not part of D-12: the date stays on tablets; can be revisited after phase 3d |

## Not Shown

The overview, hosts, service and detail pages keep their content; only the shell changes, so the messages page stands for them. The phone drawer and account sheet (S-6a, should) are not drawn; the mockup shows the must variant S-6 (pages in a row that scrolls sideways).
