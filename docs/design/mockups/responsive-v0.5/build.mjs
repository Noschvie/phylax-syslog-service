// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Writes the static mockups of phase 2 (responsive-web-gui-v0.5.md, section 10)
// into this folder. The content markup (page heading, filter panel, message
// table, pager, status bar) is copied from the viewer's templ templates as of
// commit c451514 and styled by the viewer's own app.css; shell.css adds the
// target shell (TasmoFleet design v2 at commit 7431709) and the table rules
// of M-4 and M-5. The data is invented.
//
//   node build.mjs

import { writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = dirname(fileURLToPath(import.meta.url));
const appCSS = '../../../../viewer/internal/web/static/app.css';

const esc = (s) =>
  String(s)
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');

const SEV = [
  'Emergency',
  'Alert',
  'Critical',
  'Error',
  'Warning',
  'Notice',
  'Informational',
  'Debug',
];

// [host, severity, facility, tag, text]
const sample = [
  [
    'poysbrunn',
    6,
    'user',
    'knx2mqtt',
    'GA 1/2/14 (Wohnzimmer Licht) value=1 -> tele/knx/1/2/14 published',
  ],
  [
    'tasmota-568ED0-3792',
    6,
    'user',
    'tasmota',
    'MQT: tele/tasmota_568ED0/SENSOR = {"Time":"2026-12-06T05:58:12","ENERGY":{"Power":412,"Voltage":231}}',
  ],
  [
    'poysbrunn',
    6,
    'user',
    'knx2mqtt',
    'GA 3/1/7 (Raffstore Süd Position) value=62 -> tele/knx/3/1/7 published',
  ],
  ['hadersdorf', 5, 'daemon', 'dockerd', 'container phylax-syslog-viewer health_status: healthy'],
  [
    'tasmota-7C2A11-4401',
    4,
    'user',
    'tasmota',
    'WIF: Signal weak, RSSI -84 dBm, reconnecting to AP 2',
  ],
  [
    'eibesthal',
    6,
    'authpriv',
    'sshd',
    'Accepted publickey for noschvie from 192.168.7.21 port 51844 ssh2: ED25519 SHA256:q3…',
  ],
  [
    'poysbrunn',
    3,
    'user',
    'knx2mqtt',
    'KNX tunnel 192.168.7.40:3671 timeout after 3 retries, reconnect in 5 s\n  retry 1: no CONNECT_RESPONSE within 10 s\n  retry 2: no CONNECT_RESPONSE within 10 s\n  retry 3: no CONNECT_RESPONSE within 10 s',
  ],
  [
    'poysbrunn',
    6,
    'user',
    'knx2mqtt',
    'GA 1/4/2 (Küche Licht) value=0 -> tele/knx/1/4/2 published',
  ],
  ['tasmota-568ED0-3792', 7, 'user', 'tasmota', 'HTP: Main menu'],
  [
    'ottenthal',
    6,
    'cron',
    'CRON',
    '(root) CMD (/usr/local/bin/tasmota-ota-sync.sh >/dev/null 2>&1)',
  ],
  [
    'poysbrunn',
    6,
    'user',
    'knx2mqtt',
    'GA 4/0/1 (Außentemperatur) value=-2.4 -> tele/knx/4/0/1 published',
  ],
  [
    'hadersdorf',
    4,
    'kern',
    'kernel',
    'usb 2-1: reset SuperSpeed USB device number 2 using xhci_hcd',
  ],
  ['bullendorf', 6, 'daemon', 'knx-bus-logger', 'flushed 1,284 telegrams to TimescaleDB in 41 ms'],
  ['tasmota-1F9B03-2210', 6, 'user', 'tasmota', 'RSL: RESULT = {"POWER":"ON"}'],
  [
    'poysbrunn',
    6,
    'user',
    'knx2mqtt',
    'GA 3/1/8 (Raffstore West Lamelle) value=45 -> tele/knx/3/1/8 published',
  ],
  [
    'keycloak',
    5,
    'auth',
    'keycloak',
    'type=LOGIN, realmId=neunzehn-it, clientId=phylax-syslog-viewer, userId=noschvie, ipAddress=192.168.7.21',
  ],
  [
    'poysbrunn',
    2,
    'user',
    'knx2mqtt',
    'MQTT connection to 192.168.7.10:1883 lost: EOF\nreconnecting with backoff 2 s',
  ],
  [
    'tasmota-7C2A11-4401',
    6,
    'user',
    'tasmota',
    'WIF: Connected to AP 2 (Noschvie-IoT) in mode 11n as tasmota-7C2A11-4401',
  ],
  ['eibesthal', 6, 'daemon', 'systemd', 'Started docker-compose@tasmofleet.service - TasmoFleet.'],
  [
    'poysbrunn',
    6,
    'user',
    'knx2mqtt',
    'GA 1/2/14 (Wohnzimmer Licht) value=0 -> tele/knx/1/2/14 published',
  ],
  [
    'hadersdorf',
    6,
    'daemon',
    'phylax-syslog',
    'retention: deleted 41,902 messages older than 15 days',
  ],
  ['tasmota-568ED0-3792', 6, 'user', 'tasmota', 'MQT: stat/tasmota_568ED0/RESULT = {"Dimmer":40}'],
  [
    'poysbrunn',
    6,
    'user',
    'knx2mqtt',
    'GA 2/3/1 (Heizung Bad Soll) value=22.5 -> tele/knx/2/3/1 published',
  ],
  [
    'bullendorf',
    4,
    'daemon',
    'energy-dashboard',
    'Fronius monthplot request took 8.2 s (limit 5 s)',
  ],
  [
    'poysbrunn',
    6,
    'user',
    'knx2mqtt',
    'GA 3/1/7 (Raffstore Süd Position) value=100 -> tele/knx/3/1/7 published',
  ],
  ['tasmota-1F9B03-2210', 6, 'user', 'tasmota', 'SRC: Button1'],
  [
    'eibesthal',
    3,
    'daemon',
    'dockerd',
    'level=error msg="Handler for GET /v1.47/containers/json returned error: context canceled"',
  ],
  [
    'poysbrunn',
    6,
    'user',
    'knx2mqtt',
    'GA 1/4/2 (Küche Licht) value=1 -> tele/knx/1/4/2 published',
  ],
  [
    'hadersdorf',
    6,
    'local0',
    'phylax-syslog',
    'stats: 512,084 messages today, 4 dropped (queue full)',
  ],
  [
    'poysbrunn',
    6,
    'user',
    'knx2mqtt',
    'GA 4/0/1 (Außentemperatur) value=-2.5 -> tele/knx/4/0/1 published',
  ],
];

const start = Date.UTC(2026, 11, 6, 5, 58, 41, 312);
const rows = sample.map(([host, sev, fac, tag, text], i) => {
  const t = new Date(start - i * 2317 - i * i * 97);
  const time = t.toISOString().replace('T', ' ').replace('Z', '');
  return { id: 18734521 - i, host, sev, fac, tag, text, time };
});

const rowText = (s) => s.replace(/\n/g, ' ⏎ ');

// messageRow (rows.templ); meta: the secondary line of M-4 (visible below 56.25rem);
// expand: the inline expansion of M-5 (live view).
function row(m, { live = false, expanded = false, cur = false } = {}) {
  const href = `#message-${m.id}`;
  if (cur) live = false;
  const meta = cur ? '' : `<span class="msg-meta">${m.fac} · ${esc(m.tag)}</span>`;
  const text = live
    ? `<button type="button" class="msg-toggle" aria-expanded="${expanded}"><span class="message-text">${esc(expanded ? m.text : rowText(m.text))}</span></button>` +
      (expanded ? `<a class="msg-detail" href="${href}">Open details ›</a>` : '')
    : `<span class="message-text">${esc(rowText(m.text))}</span>`;
  return `<tr data-id="${m.id}"${expanded ? ' class="is-expanded"' : ''}>
<td class="col-time"><a href="${href}"><time>${cur ? m.time : `<span class="t-date">${m.time.slice(0, 11)}</span>${m.time.slice(11)}`}</time></a></td>
<td class="col-host"><a href="#host">${esc(m.host)}</a></td>
<td><span class="severity sev-${m.sev}">${SEV[m.sev]}</span></td>
<td class="col-facility">${m.fac}</td>
<td class="col-tag">${esc(m.tag)}</td>
<td class="col-message">${text}${meta}</td>
</tr>`;
}

const head = `<tr><th>RECEIVED <span class="zone">UTC</span></th><th>HOST</th><th>SEVERITY</th><th class="col-facility">FACILITY</th><th class="col-tag">TAG</th><th>MESSAGE</th></tr>`;

const heading = (title, sub) => `<div class="page-heading">
<div><div class="eyebrow">SYSLOG</div><h1>${title}</h1><p class="subtitle">${sub}</p></div>
<div class="readonly-badge"><span class="lock-icon" aria-hidden="true">▣</span> Read-only</div>
</div>`;

const messagesFilter = `<details class="info-panel filter-panel" open>
<summary class="filter-summary"><span class="filter-summary-text"><strong>Filter</strong> · Last 24 hours</span><a class="filter-clear" href="#" aria-label="Reset filter">×</a></summary>
<form class="filter-bar" role="search">
<label class="field"><span>Time range</span><select><option>Last 24 hours</option></select></label>
<label class="field"><span>Host</span><select><option>All hosts</option></select></label>
<label class="field"><span>Severity</span><select><option>All</option></select></label>
<label class="field"><span>Facility</span><select><option>All</option></select></label>
<label class="field"><span>Tag</span><input type="text" placeholder="exact tag"></label>
<label class="field"><span>Search</span><input type="search" placeholder="words or word beginnings"></label>
<div class="filter-actions"><button class="button" type="button">Apply</button><a class="button secondary" href="#">Reset</a></div>
</form>
</details>`;

const liveFilter = `<details class="info-panel filter-panel" open>
<summary class="filter-summary"><span class="filter-summary-text"><strong>Filter</strong> · no filter</span><a class="filter-clear" href="#" aria-label="Reset filter">×</a></summary>
<form class="filter-bar live-filter" role="search">
<label class="field"><span>Host</span><select><option>All hosts</option></select></label>
<label class="field"><span>Severity</span><select><option>All</option></select></label>
<label class="field"><span>Text</span><input type="search" placeholder="all words must occur"></label>
<div class="filter-actions"><button class="button" type="button">Apply</button><a class="button secondary" href="#">Reset</a></div>
</form>
</details>`;

const messagesBody = (cur = false) => `${heading('Messages', 'Last 24 hours, newest first.')}
${messagesFilter}
<section class="info-panel panel table-panel" aria-label="Messages">
<div class="table-scroll"><table class="message-table"><thead>${head}</thead><tbody>
${rows.map((m) => row(m, { cur })).join('\n')}
</tbody></table></div>
<div class="pager"><span>30 messages</span><span class="pager-links"><span class="button disabled">‹ Newer</span><a class="button secondary" href="#">Older ›</a></span></div>
</section>`;

const liveBody = (
  cur = false,
) => `${heading('Live', 'New messages as they arrive, newest first; the page keeps the latest 100.')}
${liveFilter}
<section class="info-panel panel table-panel" aria-label="Live messages">
<div class="pager live-bar"><span class="live-status" aria-live="polite"><span class="status-indicator"></span><span>Live</span></span><span class="pager-links"><span class="live-count">100 messages</span><button class="button secondary" type="button">Pause</button></span></div>
<div class="table-scroll"><table class="message-table live-table"><thead>${head}</thead><tbody>
${rows.map((m, i) => row(m, { live: true, expanded: i === 6, cur })).join('\n')}
</tbody></table></div>
</section>`;

const statusBar = `<footer class="status-bar" aria-label="Status">
<div class="status-bar-segments"><span class="status-live">
<a class="status-segment" href="#"><span class="status-indicator" aria-hidden="true"></span><strong>Service</strong><span class="status-detail">running · 4 msg/s</span></a>
<span class="status-segment status-db"><span class="status-indicator" aria-hidden="true"></span><strong>Database</strong><span class="status-detail">5.8 M messages</span></span>
</span><span class="status-segment status-zone">times in UTC</span></div>
<span class="status-version">v2026.12.05</span>
</footer>`;

const PAGES = [
  ['overview', 'Overview'],
  ['messages', 'Messages'],
  ['live', 'Live'],
  ['hosts', 'Hosts'],
  ['service', 'Service'],
];

// Target shell (S-1 to S-6, S-9): TasmoFleet ui.Shell without sub-navigation.
function target(nav, body, { menuOpen = false, auth = true } = {}) {
  const groups = PAGES.map(
    ([key, label]) =>
      `<a class="tb-group" href="#${key}"${key === nav ? ' aria-current="page"' : ''}>${label}</a>`,
  ).join('');
  const menu = auth
    ? `<summary class="um-btn" aria-label="Account"><span class="avatar" aria-hidden="true">N</span><span class="um-first">noschvie</span><span class="um-caret" aria-hidden="true">▼</span></summary>
<div class="um-menu">
<div class="um-who"><div class="um-name">noschvie</div><div class="um-role">syslog-viewer</div></div>
<div class="um-theme"><span>Theme</span><div class="seg" role="group" aria-label="Theme"><button type="button" aria-pressed="false">Light</button><button type="button" aria-pressed="false">Dark</button><button type="button" aria-pressed="true">Auto</button></div></div>
<p class="um-note">Auto follows your system</p>
<div class="um-rule"></div>
<form><button type="button" class="um-item">Sign out</button></form>
</div>`
    : `<summary class="um-btn um-open-badge" aria-label="No sign-in"><span class="auth-badge open">No sign-in</span><span class="um-caret" aria-hidden="true">▼</span></summary>
<div class="um-menu">
<div class="um-who"><div class="um-name">No sign-in</div><p class="um-text">No Keycloak is configured (OIDC_ISSUER_URL): everyone who reaches this port can read the messages. Use only in a trusted network.</p></div>
<div class="um-theme"><span>Theme</span><div class="seg" role="group" aria-label="Theme"><button type="button" aria-pressed="false">Light</button><button type="button" aria-pressed="false">Dark</button><button type="button" aria-pressed="true">Auto</button></div></div>
<p class="um-note">Auto follows your system</p>
</div>`;
  return `<!DOCTYPE html>
<html lang="en" data-theme="light">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>${PAGES.find(([k]) => k === nav)[1]} · Phylax Syslog Viewer (mockup v0.5)</title>
<link rel="stylesheet" href="${appCSS}">
<link rel="stylesheet" href="shell.css">
</head>
<body class="v05">
<a class="skip sr-only" href="#main">Skip to content</a>
<header class="top">
<div class="tb"><div class="shell-in tb-in">
<span class="tb-brand"><a class="brand" href="#overview"><span class="brand-mark" aria-hidden="true">S</span>Phylax Syslog</a></span>
<nav class="tb-groups" aria-label="Main">${groups}</nav>
<span class="tb-fill"></span>
<details class="usermenu"${menuOpen ? ' open' : ''}>
${menu}
</details>
</div></div>
</header>
<main id="main" tabindex="-1" class="shell-in fit">
${body}
</main>
${statusBar}
</body>
</html>
`;
}

// Current shell (layout.templ at c451514), for the before/after comparison.
function current(nav, body) {
  const icons = { overview: '▦', messages: '≡', live: '◉', hosts: '⌂', service: '◈' };
  const items = PAGES.map(([key, label]) =>
    key === nav
      ? `<a class="nav-item active" href="#${key}" aria-current="page"><span class="nav-icon" aria-hidden="true">${icons[key]}</span><span>${label}</span></a>`
      : `<a class="nav-item" href="#${key}"><span class="nav-icon" aria-hidden="true">${icons[key]}</span><span>${label}</span></a>`,
  ).join('\n');
  const title = PAGES.find(([k]) => k === nav)[1];
  return `<!DOCTYPE html>
<html lang="en" data-theme="light">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>${title} · Phylax Syslog Viewer (current, c451514)</title>
<link rel="stylesheet" href="${appCSS}">
</head>
<body>
<div class="app-shell">
<aside class="sidebar" aria-label="Main navigation">
<a class="brand" href="#"><span class="brand-mark" aria-hidden="true">S</span><span class="brand-copy"><strong>PHYLAX</strong><small>Syslog Viewer</small></span></a>
<div class="nav-caption">WORKSPACE</div>
<nav>${items}</nav>
<div class="sidebar-bottom"><div class="sidebar-rule"></div><div class="version-label">v2026.12.05</div></div>
</aside>
<main class="main-content fit-viewport">
<header class="topbar">
<div class="breadcrumbs"><span>Phylax Syslog</span><span class="crumb-separator">/</span><strong>${title}</strong></div>
<div class="topbar-actions">
<span class="auth-user"><span class="status-indicator"></span>noschvie</span>
<form class="logout-form"><button class="button secondary small" type="button">Sign out</button></form>
<button class="theme-toggle" type="button" aria-label="Toggle color scheme"><span class="theme-light" aria-hidden="true">☼</span><span class="theme-dark" aria-hidden="true">◐</span></button>
</div>
</header>
<div class="page-body">
${body}
</div>
${statusBar}
</main>
</div>
</body>
</html>
`;
}

const files = {
  'messages.html': target('messages', messagesBody()),
  'live.html': target('live', liveBody()),
  'menu.html': target('messages', messagesBody(), { menuOpen: true }),
  'menu-no-sign-in.html': target('messages', messagesBody(), { menuOpen: true, auth: false }),
  'current-messages.html': current('messages', messagesBody(true)),
  'current-live.html': current('live', liveBody(true)),
};
for (const [name, html] of Object.entries(files)) writeFileSync(join(here, name), html);
console.log(`wrote ${Object.keys(files).length} mockups`);
