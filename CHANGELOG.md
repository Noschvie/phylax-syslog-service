# Changelog

All notable changes to this project will be documented in this file.

The format is based on "Keep a Changelog" and aims to make it easy for
contributors and users to follow meaningful changes over time.

Unreleased
----------

### Fixed
- **Message list fast for hosts with many messages** (#246): with more than 20,000 messages of a host in the time range, SQLite read and sorted all of them to show one page. The viewer now walks back from the newest message over at most 20,000 rows and stops when the page is full; only if that is not enough it runs the previous query. In a test with 5 million messages, a page of a chatty host took 0.6 ms instead of 230 ms (24 h) and 2 ms instead of 1.8 s (7 days). The pages are the same as before, no schema change.

2026-12-27
----------

### Added
- **State of the MQTT broker on the service page** (#236): a third tile next to the syslog service and its health checks shows whether the viewer is connected, the number of discovered devices, the broker address and since when. It also warns when the connection works but no device is found (missing read access or `SetOption19`), which the log does not show. The three tiles have the same height and the same header (#238): title, state with one dot, details; the health checks are summed up as "7 of 7 passed" in the colour of the worst check. `/healthz` and the status bar do not depend on the broker.

### Documentation
- **README presents the viewer** (#239): screenshots in light and dark with invented data (`npm run readme:screenshots` in `viewer/e2e`), a section on using it with Tasmota, and the viewer as part of the Quick Start.

### Changed
- **Line heights, button spacing and focus ring from TasmoFleet 0.66.0** (#232): body text has a line height of 1.5 (was 1.45) and all headings 1.3 (`h1` was 1.2, `h2` 1.45). Buttons side by side are 12 px apart (was 8 px in the filter panel, the pager and the message toolbar). Inside menus, segmented controls, the filter summary and the status bar the keyboard focus ring is 3 px wide; on the filter fields it now sits inside the field instead of outside, and on the delete button of the hosts table inside the button, so the table header no longer cuts it off. The values are tokens (`--lh-tight`, `--gap-btn`, `--focus-*`), checked by `typography_test.go`. The visual baselines need to be regenerated in the pinned container.
- **Device names via MQTT instead of `DEVICES_FILE`** (#230): the viewer reads the names of the Tasmota devices from their retained discovery messages (`tasmota/discovery/<MAC>/config`). New, renamed and removed devices take effect without a restart, and no device list has to be maintained. New variables `MQTT_BROKER`, `MQTT_PORT`, `MQTT_USERNAME`, `MQTT_PASSWORD` and `MQTT_CLIENT_ID`. The device column is shown when `MQTT_BROKER` is set, also while no device is known yet, so that rows of the live view always match the table header. **Action needed** when `DEVICES_FILE` is set: update the Compose file, set `MQTT_BROKER` and the credentials in `.env` and remove `DEVICES_FILE`; without `MQTT_BROKER` the device column disappears. The device file is no longer read, so only Tasmota devices have a name.
- **`development` branch retired, `main` is the only permanent branch** (#228): pull requests go to `main`, and the release workflow commits the changelog and creates the tag there. The image tag `latest` is now set by release tags only; `main` contains the current state, including unreleased changes. **Action needed** on hosts with `IMAGE_TAG=development` in `.env`: change it to `main`, because the image tag `development` is no longer updated.

2026-12-24
----------

### Changed
- **Browser tests on Playwright 1.66.1** (#221, was 1.56.1): npm package, visual test container and CI job `viewer-e2e` are raised together, because the browsers come from the container image. The build stages of the visual test container now use Debian 13 (trixie) and Go 1.27.5, like the images of service and viewer. The visual baselines were written again in the new container; they now also show the Service page with status card and health checks side by side (#218). Tests only, no change to service or viewer. Dependabot does not cover `viewer/e2e`, so later updates are made by hand.

### Fixed
- **Message detail on phones keeps its height** (#225): the reception time below the hostname took one or two lines depending on its digits, so the page moved by a line when stepping through messages, and the visual test of the page depended on the time of the run. The time now uses tabular numerals and has the full width below the read-only badge.

2026-12-19
----------

### Added
- **Retention on the overview** (#193): the database card shows the inclusive number of local calendar days with stored messages. The daily chart marks the first day with stored messages and distinguishes older counts-only days in the chart and table. Optional retention settings are fetched asynchronously from the service, cached for five minutes and used for the database limit and chart length when available.
- **Service retention settings API** (#192): `GET /api/settings` exposes the effective database, statistics and log retention in days without a token, with `Cache-Control: max-age=300`. Database and statistics values are `null` when the database is disabled; `0` means retention is disabled. This enables a viewer to adapt its retention display and chart without changing the database schema.

### Changed
- **Dates and counts use the page font** (#196): viewer dates and counts now use Geist with tabular numerals where alignment matters; log messages, IDs, addresses, tags and other technical content remain in Geist Mono.
- **Dates and counts at weight 500, chart labels darker** (follow-up to #196): as in TasmoFleet, dates and counts in the page font use weight 500, which keeps them as legible as the former Geist Mono at small sizes; the status bar detail stays 400, the pending counter of the live view 600. The axis labels of both charts are 12 px instead of 11.5 px, and they and the chart maximum use the secondary text colour (`--muted`, 7.85:1 in light) instead of `--subtle`.
- **Viewer aligned with TasmoFleet 0.60.0**: larger type below 45rem as in TasmoFleet (body text, controls and card headings 17 px, secondary lines 15 px, hints 13 px, badges 12 px; the page title keeps its size). Text colours take the TasmoFleet values: `--muted` `#47525d` (was `#48535e`) and `--subtle` light `#47525d`, dark `#a1abb5` (was `#5c6772` / `#939da7`), so hints, secondary lines and dates read darker in light and lighter in dark. The "other" part of the daily bars keeps its previous tone through its own token `--chart-other`. The read-only badge stays on one line. `docs/design/tasmofleet-reference.md` records the reference version and the intentional deviations; a test checks the phone type scale against TasmoFleet.
- **Accent and state colours from TasmoFleet** (#206): the viewer takes TasmoFleet 0.60.0's accent, ok, warning and danger colours instead of its own palette. As in TasmoFleet, text and fills are split: links and accent text use `--accent-fg`, fills, the primary button and the focus ring `--accent`; state text uses the `*-fg` colours, status dots `--good-mark`, `--warn-mark` and `--bad-mark`, and the delete button `--bad-solid` with white text. The blue is deeper, green and red darker in light; every text pair now reaches 7:1 or more. The dark text on accent fills is `#0b1015`, and the favicon takes the new accent. `tokens_test.go` checks every colour token against the TasmoFleet values (oklch converted to sRGB); a token without a counterpart must be listed as a deviation. New pull request template with a *Viewer UI* checklist. The edge of the filled delete button is 2.54:1 on the dark card; as in TasmoFleet (design-references.md row 35) the browser contrast check exempts it, because the button is identified by its label (7.02:1).
- **Service page: status card and health checks side by side** (#218): the *Syslog service* card (one third) and the *Health checks* panel (two thirds) share one row instead of being stacked, so the card no longer leaves an empty area beside it. Each tile keeps its own height. Below 56.25rem (iPad in portrait) and on phones they stack again, card first. The visual baselines of the Service page need to be regenerated in the pinned container.

### Fixed
- **Retention no longer scans the messages table when few or no messages have expired** (#182): batches are selected in received-time order through the existing index instead of walking by ID. This reduces the time the database writer is blocked during retention. If a batch fails after earlier batches committed, `host_tags.first_seen` is also refreshed from the messages that remain. No schema or normal log format change.

2026-12-13
----------

### Added
- **Tags per host in the hosts list** (#183, viewer part of #182): a host with one tag shows it as a label next to the hostname (`(no tag)` for messages without tag). A host with more tags gets a disclosure button (*n tags*, `aria-expanded`, Enter and Space); expanded, one row per tag, most recently seen first, with status (*Active*/*Quiet* after `HOST_QUIET_AFTER`), last seen, first seen and message count in the columns of the host row. More than ten tags end with *+n more*. Each tag links to the messages of the host and tag, with the shortest time range that still holds the tag's newest message, so a service that went silent opens with its last messages. Expanded hosts are kept in `localStorage` and survive the refresh of the list; sorting by a column keeps the tag rows with their host (one `tbody` per host). On a phone, count and age stand below the tag; the controls have 44 px hit areas below 75rem. Reads `host_tags`; without it the list still shows the hosts.
- **Filter for messages without tag**: `tag=-` (the RFC 5424 nil value) selects messages without tag; the filter summary and the subtitle of the message list name the tag filter (*tag mosquitto*, *no tag*). With a tag filter the list answers from `host_tags` without reading the messages table when the tag has no message in the time range (unknown tag, or a service that went silent), instead of walking the whole table.
- **Messages per host and tag** (#182, service part; the hosts list follows in a separate issue): schema version 6 adds the table `host_tags` (`hostname`, `tag`, `first_seen`, `last_seen`, `message_count`), so it is visible which service of a host still sends (e.g. `mosquitto` and `smart-irrigation` on `hadersdorf`) without a `GROUP BY` over all messages. The writer upserts one row per host and tag and batch; the trigger `messages_host_tags_delete` subtracts deleted messages in the same transaction (retention, *Delete messages*, *Remove host*) and removes rows that drop to 0; the retention moves `first_seen` to the oldest remaining message. Messages without tag are counted under the empty tag. Tags keep the normalization of the parser (RFC 3164 without `[pid]` and `:`, RFC 5424 APP-NAME, `-` = no tag); stored messages are not rewritten. No visible change in the viewer. **Migration:** viewer and service must be updated together; an older viewer refuses schema version 6. The migration reads all stored messages once in the transaction of the migration and logs `Host tags filled from stored messages` with its duration; meanwhile the UDP port is not yet open and syslog messages are lost. Details: `docs/database.md`, section `host_tags`.

### Fixed
- **Error and host filters no longer time out on large databases**: with few matches in the selected time range (for example *errors or worse* in the last 24 hours, or a quiet host), the message list walked the whole messages table backwards by id and failed with *Query failed* after the 5-second query timeout. The viewer now estimates the number of matches from `message_stats_hourly` and, for at most 20,000 matches, reads them through the severity or hostname index instead. Lists without these filters, full-text search and facility or tag filters are read as before. Viewer only; no schema change.

2026-12-11
----------

### Changed
- **Host links open recent messages** (#77): host links in the hosts list, overview, live view and message detail open the host's messages with *Last 15 minutes* selected (`range=15m` in the URL). The overview's host counts still cover 24 hours. Host links within a filtered message list retain its filters, and links promising a specific range keep that range. The selection can be changed as usual.

2026-12-08
----------

### Changed
- **Most active hosts on the overview** (#174): in the two-column layout the panel now occupies one chart column instead of the full width; the second column remains empty. The three-column and narrow single-column layouts remain unchanged.
- **Deletion progress in the hosts list and the service log**: a running deletion shows `deleting… n messages` as a second line in the host cell instead of a wrapped `deleting…` in the narrow actions column; the service logs `Host deletion progress` at most every 30 seconds. The note below the hosts list now says that the counts are the messages stored now (#169).
- **Host message counts reflect stored messages** (#169): database retention and host deletion now adjust `hosts.message_count` atomically with each deletion batch. Schema version 5 recalculates existing counts from the messages table; buffered messages are counted on flush. *Remove host* of a host that keeps sending keeps its entry for the new messages, with a new *First seen*, and the viewer says so. **Deployment:** update service and viewer together; older viewers reject the new schema. The migration counts all stored messages once on the first start; on a Raspberry Pi 4 with a few million messages this can take up to a few tens of seconds, during which the UDP port is not yet open and syslog messages are lost.
- **Hosts page: one request for the deletion status of all hosts** (#168): the viewer discovers running deletion jobs with one request instead of one per host on page load, list refresh and history restore. The service provides `GET /api/deletions` (optionally filtered by `state=running`); the session-protected viewer proxy is `GET /api/host-deletions`. Running jobs are still polled individually. **Deployment:** update the service before or together with the viewer.

### Fixed
- **No empty device column**: with `DEVICES_FILE` set but missing, invalid or without entries, the viewer no longer shows an empty *Device name* column in the message, live and hosts tables; it hides the column as without `DEVICES_FILE`.
- **Host deletion no longer aborts for hosts with many messages** (#166): *Remove host* and *Delete messages* now start a background job and immediately return `202 Accepted`, so browser disconnects and proxy timeouts cannot cancel deletion. The viewer polls progress, marks running hosts as *deleting…* and lets the dialog be closed and reopened without stopping the job. Concurrent deletion of the same host returns `409 Conflict`; the dialog then follows the running job. Failed or shutdown-cancelled jobs retain committed deletion counts in the result, logs and metrics; the dialog shows a fixed text for failed jobs, the details stay in the service log. **Deployment:** update service and viewer together because the DELETE response contract changed.

2026-12-07
----------

### Changed
- **Contrast checked as in TasmoFleet** (responsive web GUI v0.6, A-3, #148): new browser checks measure every visible text, the edge of every control and the focus ring of every Tab stop as painted, in both themes at 1180 and 375 px, on all pages, the delete dialog, menu, drawer and account sheet, the live view in each state and all eight severity levels (`viewer/e2e/wcag-contrast.spec.js`, helpers ported from TasmoFleet); a Go test checks the token pairs. Fixed what they found: secondary buttons, the Cancel button and the filter fields now have a 3:1 edge (`--control-border`), a hovered secondary button keeps it, the focus ring of the filter fields and of the message text is the accent colour, the crumb separator is darker, and the disabled pager buttons say they are disabled. Report: `docs/requirements/responsive-web-gui-contrast-report.md`.
- **Pause control of the live view next to the connection state** (responsive web GUI v0.6, R-8, #145): the *Pause* button (with icon) moved from the far right to the left of the live bar, before *Live*/*Paused*. While paused it reads *Resume*, is drawn in the warning tone and the count of held messages stands next to the state ("Paused · 12 new", "· 100+ new" at the cap); the count on the right always shows the rows in the table. While the stream is disconnected the button is disabled. The held count is outside the live region, so screen readers do not read out every new message.
- **Device name on the hosts page is a link** (responsive web GUI v0.6, M-7, #144): with a device file (`DEVICES_FILE`) the column is headed *DEVICE NAME* (also in the message and live tables), and on the hosts page the name opens the messages of its host, like the hostname; the filter stays on the hostname. Hosts without a device name show a dash and stay last when sorted. The column now also stays visible on the iPad in portrait; in the message tables it still gives way there. The browser tests run with a device file for two fixture hosts.
- **Sign-in and access denied centred** (responsive web GUI v0.6, S-12, #143): heading and card of both pages form one block in the middle of the screen instead of the top left of the content area; with the iPad keyboard or a low window the block starts at the top and the page scrolls. The *Read-only* badge no longer breaks into two lines there.
- **Viewer: acceptance tests and test report for the responsive web GUI v0.5** (phase 4): the visual regression tests run in seven projects, the five reference viewports in Chromium and both iPad viewports in WebKit, and now also show the open user menu or drawer; a load test sends 1,000 messages in 10 s to the live view. Test report: `docs/requirements/responsive-web-gui-test-report.md`. A database error in the status bar links to `/healthz` instead of a tooltip.
- **Phone header with navigation drawer** (responsive web GUI v0.5, phase 3e): below 720 px the viewer shows TasmoFleet's phone header: a menu button, the name of the area and the avatar (or *No sign-in*). The menu button opens a drawer with the five pages, the theme and *Sign out*; the avatar opens the account sheet with the content of the user menu. Escape, the × button and a tap beside the drawer close it. Without JavaScript the pages stay in the row that scrolls sideways.
- **Live view recovers on its own** (responsive web GUI v0.5, phase 3b): after the back/forward cache, when an iPad wakes up or a tab becomes visible again, the live view opens its stream again without a reload and fetches what arrived in between (`?after=<id>`), without duplicate rows. A refused stream shows *Disconnected* with a *Reconnect* button instead of "reload the page". The connection state reads *Connecting*, *Live*, *Paused*, *Reconnecting* or *Disconnected*. After a gap longer than 200 messages the stream starts with the latest ones instead of the oldest missed. While paused, the counter shows "100+ new while paused" once the page's limit is reached.
- **Viewer tables, touch and themes for iPad and phone** (responsive web GUI v0.5, phase 3d): on the iPad in portrait (below 900 px) facility and tag (and the device) move from their own columns into a second line below the message, and the hosts page hides the sender column. On a phone every message is a block: time without the date, host and severity, then the message, then facility and tag. In the live view a tap on a message shows its whole text in the row, with *Open details ›*; a second tap folds it, new messages above leave it open. Below 1200 px every control, table link and the status bar are at least 44 px high. The theme is set before the first paint (no light flash in dark mode). Hover effects only on devices with a pointer; visible keyboard focus everywhere; the full message text is no longer only a tooltip, and the hosts page shows the date of *last seen* as a second line. The warning colour is a little darker and the primary button has dark text in dark mode, so both reach 4.5:1; *Emergency* and *Alert* are bold. New browser tests check touch target sizes at 375, 820 and 1180 px and colour contrast with axe-core in both themes.
- **TasmoFleet app shell in the viewer, more room for the tables** (responsive web GUI v0.5, phase 3c): the sidebar is gone. A top bar as in TasmoFleet design v2 lists the five pages and ends with a user menu: name and role, the theme as *Light / Dark / Auto* (Auto follows the system, also when it changes) and *Sign out*; without Keycloak it shows the *No sign-in* notice with its explanation as text instead of a tooltip. The content is no longer capped at 1200 px but uses the width up to 1640 px with fluid margins, so at 1920 px about twice as much of a message is visible, and on the iPad in portrait the message column is in view again. Below 45rem (720 px) the pages move into a second header row that scrolls sideways. A skip link (*Skip to content*) is the first Tab stop. Breadcrumbs only on the message detail page (*Messages / #id*, back to the list as it was filtered). The neutral colours follow TasmoFleet v2; the severity colours are unchanged. All breakpoints are now rem values from one list (720, 900, 1100, 1200 and 1600 px). The sign-in and access-denied pages show no page links.
- **Visual test container runs as your own user** (`viewer/e2e/Dockerfile`): the image sets `HOME=/tmp`, so it runs with `--user "$(id -u):$(id -g)"` and the baselines, test results, `node_modules/` and the fixture database it writes into the checkout belong to you instead of `root`; no `sudo chown` after every run. The e2e README uses `--user` throughout and explains the one-time `chown` of files left by earlier runs as `root`.

### Fixed
- **Visual regression test of the hosts page fails on every later run** (#159): the date below *last seen* is not a `<time>` element, so `visual.css` did not hide it and the screenshot changed with the time of the run. It is now hidden like the other times. The e2e README explains which files the container leaves owned by `root` and when to take them back.

2026-12-06
----------

### Fixed
- **Links on the overview open an empty page:** a click on one of the most active hosts (and on the links of the cards) showed an empty page instead of the host's messages. The boosted links inherited `hx-select="#overview-content"` and `hx-swap="outerHTML"` from the container that refreshes the overview every 60 s, so htmx looked for `#overview-content` in the message list, found nothing and replaced the page with it. The container (and the one of the service page) now declares `hx-disinherit="hx-select hx-swap"`. The bars of the daily chart were not affected, as SVG links are not boosted.

2026-12-05
----------

### Added
- **Sortable host list** (#134): a click on a column header of the hosts page sorts the hosts by that column, a second click reverses the order; the sorted column shows ▲ or ▼ (and `aria-sort` for screen readers). Times, counts and the severity sort by their values, not by the displayed text (*5 min ago*, *12,480*); text columns sort case-insensitively with numbers in natural order (`tasmota-2` before `tasmota-10`). Times and counts start with the newest or largest, the severity with the most severe, text columns from A to Z; hosts without a value (unknown device, sender or severity) stay at the end, ties are ordered by hostname. Sorting happens in the browser without a request and lasts until the page is reloaded, which shows the server order again (most recently seen first). After deleting a host the list is reloaded in that order as well.
- **Messages per day on the overview** (#123): a second chart next to the messages per hour shows the messages of the last 31 days per local day (`TZ`), the last bar being today so far. The bars are stacked by severity (errors 0–3 red, warnings yellow, the rest grey); days without messages show as 0, days before the start of the statistics as *no data*, so they are not mistaken for an outage. A click on a bar opens the message list of that day (new `range` value `YYYY-MM-DD`, with the same local day boundaries, as long as the message retention still holds the messages); tooltip and accessible name give date, total, errors and warnings. *Show as table* lists the days as numbers and stays open across the refresh. Desktop and iPad landscape show both charts side by side and the most active hosts below (above 1600 px as a third column); iPad portrait stacks the daily chart below the hourly one. Reads `message_stats_history` (schema version 4, see below); deleted messages stay counted, *Remove host* removes the host's counts.
- **Message counts independent of the message retention** (service part of the 31-day chart, #123 follows in the viewer): schema version 4 adds the table `message_stats_history` (messages per UTC hour, host and severity) filled by an insert trigger only, so deleting messages (retention, *Delete messages* of a host) leaves it untouched. New variable `SYSLOG_STATS_RETENTION_DAYS` (default 400, `0` = keep everything) deletes old buckets in the daily database retention run; its line reports them as `statsDeleted` and `statsOlderThan`. The migration fills the table from `message_stats_hourly`, so the history covers the messages still in the database (at most `SYSLOG_DB_RETENTION_DAYS`) and grows from then on; deploy it before the viewer chart. No visible change in the viewer. **Migration:** viewer and service must be updated together; a viewer of an older release refuses schema version 4. Details: `docs/database.md`, section `message_stats_history`.
- **Service log as file** (#114): new variable `SERVICE_LOG_FILE` writes the service's own logs (start, retention runs, warnings, errors) also to a file, in addition to stdout. The file is rotated by size (`SERVICE_LOG_MAX_SIZE`, default 10 MB); rotated files are compressed and deleted after `SERVICE_LOG_MAX_BACKUPS` files (default 5) or `SERVICE_LOG_MAX_AGE` days (default 30). The Compose files turn it on with `/var/log/phylax-service/phylax-syslog-service.log` in the new bind mount `./volumes/service-log`, which must be created and owned by the container user before the update (`docs/deployment.md`, "First start"). A file that cannot be written never stops the service.
- **Delete hosts in the viewer:** the hosts page has a delete button per host. A confirmation dialog shows the host's details and offers *Delete messages* (messages and log files, including rotated and compressed ones) or *Remove host completely* (also the host entry). The viewer forwards the request (`POST /api/delete-host`, CSRF-protected, every user with the `syslog-viewer` role) to the new service endpoints `DELETE /api/hosts/{host}/messages` and `DELETE /api/hosts/{host}`. Both require the shared secret `SERVICE_API_TOKEN`, set in service and viewer; without it the endpoints answer 404, so deletion is off by default. The Compose files do not pass the variable yet. Details in `docs/IMPLEMENTATION.md`.

### Changed
- **Remove host also deletes its message count history** (#126): *Remove host completely* (`DELETE /api/hosts/{host}`) now also deletes the host's rows in `message_stats_history`, so a test or junk host no longer stays in the daily chart for up to `SYSLOG_STATS_RETENTION_DAYS`; a message arriving afterwards starts a new history. *Delete messages* keeps the history unchanged, as it records what was received. The response and the log lines of service and viewer report the new `deletedHistoryRows`; the delete dialog explains the difference. Details: `service/README.md`, "Deleting a host".
- **Message detail easier to reach and to use:** the detail page was only reachable through the time link, a small target on the iPad. Now a click anywhere in a row of the message list, the live view or the context table opens it (the host link keeps its target, Ctrl/⌘-click and middle click open a new tab, selecting text does not navigate). The detail page formats JSON in the message text on the server, also after a prefix such as `MQT: tele/…/SENSOR =`, with a *Raw | Formatted* toggle; invalid JSON shows the raw text. *Copy text* and *Copy link* copy the message or its permalink (respecting `BASE_PATH`; without a secure context the text is selected instead). *Older* / *Newer* and the keys ← / → step through the filtered list the page was opened from (the list passes its filter on to the detail link), or through the same host for permalinks and the live view; the keys are ignored in form fields, in horizontally scrolling areas, with modifiers and while text is selected. A new link shows the number of messages of the same host and tag in the last 24 h and opens them as a filtered list.
- **Collapsible filter panel on narrow screens:** below 1100 px the filters of the message list and the live view took up to three rows (one per field below 680 px), on the iPad several table rows. The panel now collapses to a one-line summary of the active filters (*Filter · Last 24 hours · poysbrunn · WARN or worse · 100 messages*, or *no filter*) with an **×** that resets the filter. It is collapsed by default, remembers the last state per page (list, live) in the browser and collapses after **Apply**; it stays open when the query failed. Above 1100 px the panel is always open and looks as before.
- **Retention logs every run with its duration:** the file retention logged runs without deletions only at debug level, the database retention not at all, and neither logged how long a run took. Both now log every run at info level, also when nothing expired (`No expired log files`, `No expired messages`), with the new attribute `durationMs`; the database retention includes the incremental vacuum in it.
- **Overview refreshes itself:** the cards, the hourly chart and the most active hosts were only read when the page was opened, so they could contradict the status bar (e.g. the service card still *Healthy* while the bar said *Failing*). The overview now reloads its content every 60 s without a page reload and shows the time of its figures in the subtitle (*… · updated 13:45*). The overview, the service page (30 s) and the status bar (30 s) refresh only while the browser tab is visible; returning to the tab refreshes them at once if their time has passed.
- **Overview fits the iPad:** below 1100 px the four cards broke into two rows and the chart moved above the most active hosts at full width, where it also grew taller with the panel width; at 1024 × 768 (iPad landscape) the page was 982 px high. Cards and panels now stay side by side down to 900 px, the chart height follows the window height (96–180 px) instead of the width, and the status bar hides the time zone below 1000 px. The overview now fits iPad portrait and landscape, also with the Safari toolbar.

### Fixed
- **Delete dialog simpler:** the field to type the host name is gone, the Delete button is active at once, and *Remove host completely* is preselected. The dialog opens with the focus on *Cancel*, so an Enter right after opening does not delete.
- **Deleting a host from the hosts page** (#132): the delete button did nothing when the page was opened through the sidebar, because its script was only included in the page head, which the boosted navigation does not load, and bound its handlers once on page load. The dialog is now rendered by the server (form action with `BASE_PATH`, CSRF token of the session) and a delegated handler in `app.js` opens it, also after the list reloads; the dialog shows the host's device, message count, first and last seen, errors appear inside it and the result as a notice, after which the list reloads without a full page load. The button is shown only when deleting can work: with sign-in, `SYSLOG_SERVICE_URL` and `SERVICE_API_TOKEN` in the viewer (read at start-up, its start log reports `hostDeletion`); otherwise `POST /api/delete-host` answers 404. Host names are escaped in the request to the service. **Configuration:** both Compose files now pass `SERVICE_API_TOKEN` to service and viewer, `.env.example` documents it; set it in `.env` and `HEALTH_HOST=0.0.0.0`. Details: `viewer/README.md`, "Deleting hosts".
- **Daily table state lost on a quick reload:** the open state of *Show as table* on the overview was stored only in the `toggle` event, which the browser dispatches asynchronously; reloading or leaving the page right after the click could drop it. The state is now also stored when the page is hidden (`pagehide`). The e2e test waits for the stored state before reloading, which made `messages per day` fail intermittently in CI.

2026-12-03
----------

### Added
- **Service page in the viewer** (#95): the health checks of the syslog service moved from the overview to a new tab **Service** (`/service`) with status, version and checks; it refreshes every 30 s while it is open. The status bar at the bottom shows the service state on every page (see below). The overview keeps the *Syslog service* card, which now links to the service page; it no longer scrolls far down because of the checks.
- **Status bar in the viewer** (#99), as in TasmoFleet: fixed to the bottom of every page with the segments *Service* (state and version, links to the service page), *Database* (size and number of messages, red when not available) and the time zone, and the viewer version on the right. Service and database load after the page and refresh every 30 s. It replaces the page footer; below 680 px only the service and the version are shown.
- **Device names in the viewer:** new variable `DEVICES_FILE` points to a JSON list of known devices (hostname, device name, IP address, firmware), e.g. the Tasmota devices of a fleet. The message list, the live view, the hosts page and the context table show the device name in a new **Device** column after the host; the overview shows it below the host in *Most active hosts*; the detail page adds a *Device* field. Messages are matched by hostname, then by sender address. The file is read at start-up; a missing or invalid file only logs a warning. Format and setup: `viewer/README.md`, section "Device names".
- **Viewer below a path:** new variable `BASE_PATH` (e.g. `/syslog`) publishes the viewer below a path of an existing host, e.g. `https://server.example.com/syslog/` behind Nginx Proxy Manager. Links, assets, forms, the live stream and redirects use the prefix; the session cookie path is `BASE_PATH` and the state cookie path `BASE_PATH/auth`. `/healthz` answers at the root and below the base path, so the Docker health check is unchanged. Setup: `docs/deployment.md`, section "Below a path of an existing host" (requirements P-1 to P-7 of `docs/requirements/responsive-web-gui-v0.4.md`).

### Fixed
- **Live view showed "Waiting for messages…" below the messages:** the `.pager` style overrode the `hidden` attribute of the hint.
- **Compression could leave incomplete archives and delete the original:** the service wrote the ZIP archive directly under its final name `<file>.log.zip` and ignored errors when finishing it, then deleted the rotated file in any case. A full disk lost the log lines, and readers such as backups could see a half-written archive (the contract test failed intermittently on it). The archive is now written to `<file>.log.zip.tmp`, synced and renamed when complete; the original is deleted only after that. Retention also removes expired `.log.zip.tmp` files left behind by a crash.
- **Viewer showed new pages with an old stylesheet after an update** (#100): static files were cached for an hour under fixed URLs. The stylesheet, scripts and favicon now carry the asset version (`app.css?v=2026.12.02.1`) and are cached for a year; development builds (`dev`, `development`) use the start time instead, so every restart loads them again. Fonts keep their URLs (referenced by `app.css`).
- **Overview timed out on large databases** ("context deadline exceeded" after 5 s): the 24 h figures, hourly chart and top hosts read every message of the last 24 h, three times per page. Schema version 2 replaces `messages_received_at` and `messages_hostname_received_at` with the covering indexes `messages_received_at_severity_hostname` and `messages_hostname_received_at_severity`. Schema version 3 adds `message_stats_hourly` (messages per hour, host and severity, kept by triggers); the overview reads its counts from there and only counts the started hour at the start of the 24 h window from the messages. With 500,000 messages per day the overview queries drop from about 0.2 s to under 0.01 s in the `sqlite3` CLI, independent of the message rate.
- **Migration:** the service applies versions 2 and 3 at start (building the indexes and filling `message_stats_hourly` takes a few seconds on large databases). Viewer and service must be updated together; a viewer of an older release refuses the new database. Details: `docs/database.md`, section `message_stats_hourly`.

### Changed
- **Whole messages on Messages and Live:** the message column no longer cuts the text off with "…"; the table scrolls horizontally inside its panel, so every message can be read on one line. Table rows show at most 2,000 characters of a message (the detail page shows all of it); the context table of the detail page keeps the cut-off.
- **List pages keep the window height** (#96), as in TasmoFleet: on *Messages*, *Live* and *Hosts* the heading, filters, pager and status bar stay in place and only the table scrolls, with a sticky header row. The table grows and shrinks with the window and on iPad rotation. Going back from a message to the list restores its scroll position. In the live view, new messages no longer push the rows out of view while the table is scrolled down; at the top it follows the newest message. Below 680 px the page scrolls as before.
- **Live view keeps 100 rows** instead of 500 (`data-live-max`), also as cap for the rows held back while paused. The first connection looks back over the latest 200 messages instead of 1,000 and shows the matching ones, so opening the live view no longer sends up to 1,000 rows of which the page keeps only 100.
- The viewer refuses to start when `OIDC_CALLBACK_URL` does not end in `BASE_PATH` + `/auth/callback` (with an empty `BASE_PATH`: `/auth/callback` as before), or carries a query. The post-logout redirect is now the callback URL without `/auth/callback`; for viewers at the root this is the same as before.

2026-12-01.8
------------

### Changed
- **The service is now written in Go** (`service/`); the Node.js implementation is removed. Configuration, log files (names, line format, rotation, compression, retention), message database, `/health` and the viewer stay the same: the Go service was tested against recorded results of the Node.js implementation (53 parser cases) and the contract tests were run against both before the switch. The image is a static binary on distroless (no shell).
- **Migration** when updating from `2026.12.01.7` or earlier:
  - `NODE_ENV` is no longer read. Use `LOG_FORMAT=text` instead of `NODE_ENV=development` for readable service logs; `json` is the default.
  - **Service log format:** JSON from Go's `log/slog`, e.g. `{"time":"2026-12-01T15:48:20.565+01:00","level":"INFO","msg":"…"}`; pino wrote numeric levels and epoch milliseconds. Adjust log collectors that parse the level or the time.
  - **Metrics:** `nodejs_heap_used_bytes` and `nodejs_eventloop_delay_p99_seconds` are gone, `phylax_syslog_build_info` has the label `go` instead of `nodejs`. New are the standard Go and process metrics (`go_goroutines`, `go_memstats_*`, `process_cpu_seconds_total`, …). All `phylax_syslog_*` metrics are unchanged. Update dashboards and alerts that use the removed ones.
  - **No shell in the image:** `docker exec phylax-syslog sh`, `wget` or `ls` do not work. `docker exec phylax-syslog /phylax-syslog-service healthcheck` prints the health report; the Docker health check uses the same command.
  - `LOG_LEVEL=trace` and `fatal` still work and mean `debug` and `error`.
- The daily rotation now happens within a minute after midnight, also for hosts that send nothing; before, a quiet host was rotated with its next message.

### Removed
- Node.js implementation (`src/`, root `Dockerfile`) and its runtime dependencies. npm is only used for development tooling (contract tests, ESLint, Prettier, release script).

2026-12-01.7
------------

### Changed
- **Default `HEALTH_PORT` is now `8091`** (was `8080`), next to the viewer's `8090`; 8080 is used by many other services. The port lives inside the container, so nothing changes unless you reach it from outside. **Migration:** if you publish the port or scrape `:8080` (Prometheus, Uptime Kuma) without setting `HEALTH_PORT`, either change the mapping and targets to `8091`, or keep the old port with `HEALTH_PORT=8080` in `.env`. The Docker health check and the viewer's `SYSLOG_SERVICE_URL` in the Compose files follow the variable automatically.

2026-12-01.6
------------

### Security
- npm `overrides` lift three transitive dependencies to fixed versions, for which the direct dependencies do not allow an update yet:
  - `readdir-glob` 4 (via `archiver`, **in the image**) with `minimatch` 11: GHSA-g3hv-75wg-m249, denial of service through glob patterns. The service only uses `archive.file()`, so the vulnerable code was not reached.
  - `glob` 14.0.6 or later (via Jest, development only): GHSA-3g3m-2fjr-6pw4 and a second GitHub advisory for `glob` 13.0.5 to 14.0.5, which `npm audit` does not list yet. This is outside Jest's own `^13` range; unit, integration and coverage runs pass with it.
  - `minimatch` 11 (via nodemon and Jest coverage, development only).
  `npm audit` reports no vulnerabilities. Remove the overrides once `archiver`, Jest and nodemon require the fixed versions themselves.

### Added
- Phylax Syslog Viewer, phase 4:
  - **Sign-in with Keycloak** as in the PMSS API Tester: authorization code flow with PKCE, confidential client `phylax-syslog-viewer`, server-side session (8 h), CSRF-protected sign-out that also ends the Keycloak session. Only users with the client role `syslog-viewer` (from the signed access token) see messages; others get "Access denied". Variables `OIDC_ISSUER_URL`, `OIDC_INTERNAL_URL`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `OIDC_CALLBACK_URL`, `OIDC_COOKIE_SECURE`, `OIDC_REQUIRED_ROLE` (also in both Compose files and `.env.example`). Without `OIDC_ISSUER_URL` the viewer stays open and shows "No sign-in" in the top bar.
  - **Browser tests** with Playwright (`viewer/e2e/`) against a Keycloak test double, run in CI (job `viewer-e2e`); visual regression tests for the pinned container.

### Changed
- Compose files swapped roles: `docker-compose.yml` now runs the **pre-built images** from GHCR (for operation), `docker-compose_dev.yml` **builds** service and viewer from the checkout (for development). The new variable `IMAGE_TAG` selects the version of both images (default `latest`) and replaces `VIEWER_TAG`. Both files name the services `phylax-syslog` and `phylax-syslog-viewer` and read `.env` only if it exists. `npm run docker:run` builds and starts both from source.

2026-12-01.5
------------

### Fixed
- RFC 3164 messages (no year in the time stamp) were dated one year back as soon as their time stamp was even a second ahead of the reception time, e.g. with a sender clock that runs slightly ahead. The parser now takes the year that puts the time stamp closest to the reception time, which also handles New Year in both directions.

### Added
- Phylax Syslog Viewer, phase 3:
  - **Message detail** (`/messages/{id}`): all fields, reception and message time with their difference, multi-line text, structured data, and the 25 messages of the same host before and after.
  - **Live view** (`/live`): new messages within about a second via server-sent events, filtered by host, severity and text, with pause and resume. One database poller serves all browsers. It resumes without gaps after a lost connection.
  - **Host list** (`/hosts`): last sender address, first and last seen, message count, last severity; quiet hosts are marked.
- Viewer variables `LIVE_POLL_INTERVAL` (default `1s`) and `HOST_QUIET_AFTER` (default `24h`, also in the Compose files and `.env.example`).

2026-12-01.4
------------

### Added
- Phylax Syslog Viewer, phase 2 (`viewer/`, image `ghcr.io/noschvie/phylax-syslog-viewer`): read-only web GUI in Go (templ, HTMX) in the look of TasmoFleet and the PMSS API Tester. Overview with service status, messages and errors of the last 24 hours, hourly chart, most active hosts and database size; message list with filters (time range, host, severity, facility, tag), full-text search and paging. Strict Content Security Policy, distroless image with built-in health check. Docs: `viewer/README.md`.
- Compose profile `viewer` (`docker compose --profile viewer up -d`, port 8090), variables `VIEWER_PORT` and `VIEWER_TAG`.
- CI job for the viewer; `docker-build` and `cleanup-ghcr` handle both images.

2026-12-01.3
------------

### Fixed
- The default `SYSLOG_UDP_BUFFER_SIZE=81920` made the socket receive buffer smaller than the Linux default, so bursts of messages were dropped earlier than necessary. The default is now 1 MiB (burst test with 5,000 messages: 3,659 instead of 1,573 received).

### Added
- Warning at startup when the kernel caps the receive buffer at `net.core.rmem_max`, with the command to raise it.
- Metrics `phylax_syslog_udp_receive_drops_total` (datagrams dropped by the kernel), `phylax_syslog_udp_receive_queue_bytes` and `phylax_syslog_udp_receive_buffer_bytes`.

### Changed
- The send buffer of the receive socket is no longer set (the socket never sends).

### Added
- Optional message database (`SYSLOG_DB_ENABLED=true`): every message is written into a SQLite database in addition to the log files, as data source for the planned Phylax Syslog Viewer. Built-in `node:sqlite`, WAL mode, batches every second (`SYSLOG_DB_FLUSH_INTERVAL`), full-text index, hosts table, own retention (`SYSLOG_DB_RETENTION_DAYS`, default 14 days). Schema reference: `docs/database.md`.
- `/health` check `database` and metrics `phylax_syslog_db_*`.
- Data volume `./volumes/data` (`/var/lib/phylax`) in the Compose files and the image.
- `npm run fixture:db`: contract fixture database for the viewer tests.

### Added
- Design document for the planned web GUI, the Phylax Syslog Viewer: `docs/design/viewer-design-v0.2.md`.

### Changed
- Copyright holder in SPDX headers and the README license notice is `Noschvie`.

2026-12-01.2
------------

### Added
- `GET /metrics` in Prometheus text format: messages by format, bytes, write and compression durations, errors, buffered lines, active loggers, overflow, rotations, retention, build info, memory and event loop delay. No new dependency.
- `GET /health` returns a JSON report with the checks `udp`, `storage`, `flush`, `compression`, `retention` and `loggers` and an overall status `ok`, `degraded` or `fail`. Only `fail` answers `503`.
- `HEALTH_HOST` and `HEALTH_PORT` (default `127.0.0.1:8080`) for the endpoint; the Docker health check uses `HEALTH_PORT`.
- The image version (`APP_VERSION`, e.g. `2026.12.01.1`) is shown in `/health`, `/metrics` and the start-up log.
- New documentation `docs/monitoring.md` with Prometheus scrape config, example alerts and Uptime Kuma setup.

### Changed
- `/health` answers with JSON instead of plain `OK` / `NOT READY`, and also checks the log directory, write errors and the flush timer, not only the UDP socket.

2026-12-01.1
------------

### Fixed
- Releases never produced Docker images: the release workflow pushes `main` and the tag with `GITHUB_TOKEN`, which does not trigger other workflows. It now starts the Docker Build explicitly for the tag, `main` and `development`; the Docker Build workflow can also be run manually.
- Image version tags: date versions are not valid SemVer (leading zeros), so `type=semver` produced no or wrong tags. Release images are now tagged with the version without `v`, e.g. `2026.12.01.1`. The `YYYY.MM` tag is no longer created.

### Added
- Release versions with sequence number for further releases on the same day (`vYYYY.MM.DD.N`). The release workflow checks the version format and stops if the tag already exists.

2026-12-01
----------

### Removed
- Configuration variables that were validated but had no effect: `SYSLOG_UNZIPPED_FILE_SIZE_LIMIT`, `SYSLOG_DATE_TIME_FORMAT`, `SYSLOG_DAY_SWITCH_MESSAGE_DELAY`, `SYSLOG_MAX_PROCESSING_DELAY`, `SYSLOG_MAX_RECEPTION_DELAY`, `SYSLOG_NO_DELAY_CHECK_LOGGERS`. They can stay in existing `.env` files, they are ignored.
- Unused dependencies `ini` and `supertest`.

### Changed
- The Docker image runs as the unprivileged user `node` (UID/GID 1000) instead of root. Only `/var/log/syslog` is writable for it (previously `chmod 777`).
- The image health check uses BusyBox `wget`; `curl` was removed from the image.
- Prettier is the only formatter, ESLint checks code quality only. Lint and format cover the whole repository, including `test/`; CI checks the formatting.

### Added
- `.dockerignore`, so `.git`, `node_modules`, local `.env` files and logs are no longer sent as Docker build context.
- `.git-blame-ignore-revs` for the formatting commit.

### Added
- Logger limit `SYSLOG_MAX_LOGGERS` (default 1000): when reached, messages of new hosts are written to `_overflow.log` instead of a new file per host. Protects memory and file count against spoofed hostnames.
- Idle release `SYSLOG_LOGGER_IDLE_TIMEOUT` (default 1 hour, `0` = never): loggers of hosts that sent nothing for that long are removed from memory; their file stays.

### Changed
- Control characters in log lines are escaped as `#` + octal code (`#012` for a line break), so every message is exactly one line. Tabs are kept.
- Log line fields are separated by single spaces; lines of messages without tag no longer contain a double space.
- The shutdown runs only once, further signals are logged.

### Fixed
- Trailing line breaks and NUL bytes appended by many senders produced empty lines in the log files.
- Multi-line RFC 3164 and Phylax-format messages were cut off after the first line.
- The service exited with code 0 after an uncaught exception or unhandled rejection; it now exits with code 1.
- After a restart past midnight, the previous day's `<host>.log` was not rotated and new messages were appended to it.
- Hostnames that map to the same file name (e.g. `a/b` and `a_b`) got two loggers writing to the same file.

### Added
- Log retention: rotated files and `.zip` archives whose file-name date is older than `SYSLOG_LOG_RETENTION_DAYS` are deleted at startup and daily at 00:30 local time. `SYSLOG_LOG_RETENTION_DAYS=0` keeps everything. **Note:** the variable existed before without effect; with the default of 30, existing archives older than 30 days are deleted on the first start after the update.

### Fixed
- RFC 5424 timestamps in UTC (`Z`) were not recognized; such messages ended up as raw text in a file named after the sender's IP address.
- RFC 5424 offsets with minutes below zero (e.g. `-03:30`) were converted wrongly.
- RFC 5424 structured data containing spaces leaked into the message text, and multiple spaces in messages were collapsed. Structured data is now parsed properly and kept separately; the message text is preserved unchanged.

### Fixed
- `LOG_LEVEL` and `NODE_ENV` from `.env` were ignored for local runs, because the service logger was created before `.env` was loaded. `.env` is now loaded by `src/utils/env.js`, which every module reading the environment imports first. The dotenv start-up banner (`injected env ...`) is suppressed.
- Without `SYSLOG_LOG_DIR` the default log directory was a `logs/` directory next to the project instead of inside it.

### Changed
- `.env.example` now defaults to `SYSLOG_LOG_DIR=/var/log/syslog`, matching the volume mount of the Compose files. Previously `./logs` made Docker setups write the files inside the container instead of the volume. For local runs set `SYSLOG_LOG_DIR=./logs`.

### Added
- Tests for `.env` loading and the default log directory.

### Changed
- License changed from MIT to the GNU Affero General Public License v3.0 or later (`AGPL-3.0-or-later`). All JavaScript files carry an SPDX header.
- Documentation restructured: `README.md` is a short overview, details moved to `docs/` (`architecture.md`, `configuration.md`, `deployment.md`, `development.md`, `roadmap.md`) and were checked against the current code.

### Removed
- Outdated or duplicate documents: `README_NODEJS.md`, `ARCHITECTURE.md`, `ENV_CONFIGURATION.md`, `DOCKER_TIMEZONE.md`, `IMPLEMENTATION_ROADMAP.md`, `docs/IMPLEMENTATION_SUMMARY.md`, `SETUP_SUMMARY.md` (content merged into `docs/` where still accurate).

### Fixed
- Messages arriving while a flush was writing to disk were silently dropped (the buffer was cleared after the asynchronous write). The buffer is now swapped out before writing, and all file operations of a logger (append, rotate) are serialized, so a rotation can no longer rename a file that is still being written.
- Daily rotation named the previous day's file with the new day's date. Rotated files are now named after the day their messages belong to.
- A second size-based rotation on the same day overwrote the first rotated file / its `.zip`. Further rotations now get a counter suffix (`host.YYYY-MM-DD.1.log`, `.2.log`, ...).
- After a restart the size of an existing log file was ignored until the first flush.
- Structured log data and error details were silently discarded: all pino calls used `logger.x(msg, obj)` instead of `logger.x(obj, msg)`. Errors are now logged as `err` including the stack trace.
- `docker-compose_dev.yml` overrode the image's HTTP health check with a TCP check on port 514 (which is UDP), so the container always became unhealthy. The override was removed; `npm run healthcheck` now queries `/health` as well.
- An error of the internal health server (e.g. port 8080 in use) no longer terminates the service.

### Added
- Regression tests for `SyslogLogger` (flush race, daily and size rotation, restart).

2026-11-30
----------

### Changed

- Updated project dependencies.

2026-10-07
----------

### Changed

- Updated project dependencies to their latest compatible versions.
- No functional changes.

2026-08-12
----------

### Added
- New GitHub Actions workflow to clean up GHCR (GitHub Container Registry) images (`cleanup-ghcr.yml`).

### Changed
- Updated Node.js version to 26 in GitHub Actions workflows.
- Extended Dependabot configuration to cover multiple package ecosystems (npm, Docker, GitHub Actions).

### Security
- Bumped transitive dependency `brace-expansion` (5.0.8→5.0.9, 1.1.16→1.1.18, 2.1.2→2.1.4) to pick up upstream fixes (Dependabot, PR #9).

2026-07-28
----------

### Fixed
- Docker health check was always failing: `docker-compose.yml` used a TCP check on port 514 (which is UDP) via `net.createConnection`, overriding the correct `curl`-based HTTP check defined in the Dockerfile. Fixed by replacing the health check in `docker-compose.yml` with `curl -fsS http://127.0.0.1:8080/health`, consistent with the Dockerfile.

### Changed
- Removed redundant `stop_signal: SIGTERM` from `docker-compose.yml` (Docker default).

2026-07-25
----------

### Added
- Integrated HeartbeatSender into the main application startup (src/index.js) to support periodic health monitoring via UDP heartbeat messages.
- Local time support in log files with timezone configuration via TZ environment variable
  - New `formatLocalDateTime()` utility function for proper local timezone handling
  - New `getLocalDateString()` utility for local date calculations
  - TZ variable support in both `.env` and Docker configurations
- Environment configuration best practices documentation:
  - ENV_CONFIGURATION.md - Best practices for managing environment variables
  - ENV_CONSOLIDATION_SUMMARY.md - Summary of .env file consolidation
- Environment-based configuration for Docker:
  - docker-compose.yml and docker-compose_dev.yml now use `${VARIABLE}` syntax for all settings
  - All configuration now comes from `.env` file (single source of truth)
  - Support for environment-specific `.env` files (.env.dev, .env.staging, .env.prod)
- Consolidated `.env.example` template with setup guides for 4 scenarios:
  - Local development (npm start)
  - Docker development (docker-compose)
  - Docker production (docker-compose)
  - Multiple environments (CI/CD with --env-file)

### Changed
- Updated ESLint configuration to use modern Flat Config format (eslint.config.js) with ESLint 10.8.0
- Migrated Prettier configuration to dedicated `.prettierrc` file for better tooling compatibility
- Removed legacy ESLint and Prettier configuration from package.json to avoid conflicts
- Enhanced `.prettierignore` to properly exclude build artifacts, config files, and Docker configurations
- Installed `eslint-plugin-import` to support import validation in Flat Config
- Log timestamps now display in local time instead of UTC for better readability
- syslogMessage.js: `getFormattedLine()` and `getExtendedFormattedLine()` now use local time formatting
- syslogLogger.js: `_getCurrentDate()` now uses local time for file rotation logic
- Dockerfile: Added `tzdata` package to support timezone configuration in Docker containers
- docker-compose.yml: Environment variables now reference `.env` file for centralized configuration
- docker-compose_dev.yml: Environment variables now reference `.env` file for centralized configuration
- `.env.example`: Enhanced with detailed comments and 4 setup scenario guides
- `.env`: Added SYSLOG_LOG_FORMAT and TZ variables
- README.md: Updated with notes about local time and environment configuration

### Removed
- Deprecated `.env.docker.example` (consolidated into `.env.example` with scenario-based documentation)

Guidelines
----------
- Add a short, plain-language entry for each pull request or notable change.
- Use categories such as Added, Changed, Deprecated, Removed, Fixed, Security.
- Keep entries under Unreleased until you create a release tag, then move them
  under the release date/version.
- Routine dependency updates (dev tooling, transitive dependencies, and
  GitHub Actions) are tracked via Dependabot PRs and the Git history, and are
  not listed individually here. Only dependency changes with user-visible impact
  (runtime dependencies, security fixes, or changed system requirements) get an entry.

Example entry
-------------
```markdown
### Fixed
- Prevent crash when X is missing on startup (PR #123)
```
