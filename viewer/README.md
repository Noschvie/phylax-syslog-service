# Phylax Syslog Viewer

Read-only web GUI for the message database of the Phylax Syslog Service, in the look and feel of TasmoFleet and the PMSS API Tester. Design: [../docs/design/viewer-design-v0.2.md](../docs/design/viewer-design-v0.2.md).

Status: phase 4 (version 1 complete). Pages:

- **Overview:** service status, messages and errors of the last 24 hours, hourly chart, messages per day (up to 31 local days, stacked by severity and also as a table), most active hosts and database size and stored calendar days. A marker identifies the oldest day with stored messages; earlier counts-only days are dimmed and cannot be opened. With `SYSLOG_SERVICE_URL`, retention settings are fetched asynchronously and cached for five minutes: the database limit is shown when enabled and the chart is shortened for statistics retention below 31 days. Settings appear on a subsequent page refresh; missing settings leave the default chart and omit the limit. The overview refreshes every 60 seconds while visible. Clicking a most active host opens its messages for the last 15 minutes, although the host counts cover 24 hours.
- **Messages:** device name next to the host when `MQTT_BROKER` is set; filter by time range, host, severity, facility and tag, full-text search, paging. A click anywhere in a row (except on the host) opens the detail page; Ctrl/⌘-click or a middle click opens it in a new tab, and selecting text in a row does not navigate.
- **Message detail:** all stored fields (and the device from the Tasmota discovery), reception and message time with their difference, multi-line text with its line breaks, structured data, and the up to 25 messages of the same host before and after. Host links open the last 15 minutes; *All messages of …* opens all messages. JSON in the text (also after a prefix such as `MQT: tele/…/SENSOR = {…}`) is shown indented, with a *Raw | Formatted* toggle. *Copy text* and *Copy link* (permalink) buttons. *Older* / *Newer* (also ← / →) step through the filtered list the page was opened from, or through the same host for permalinks and the live view. A link shows how many messages of the host with the same tag arrived in the last 24 h.
- **Live:** new messages appear at the top as they arrive (about one second), filtered by host, severity and text; pause and resume; the page keeps the latest 100 rows. A host link opens its messages for the last 15 minutes. The stream reopens without a reload after back/forward, when the tab becomes visible again (an iPad waking up) and with *Reconnect*, and fetches what arrived in between.
- **Hosts:** every sender with last sender address, first and last seen, stored message count and severity of the last message; hosts without a message for `HOST_QUIET_AFTER` are marked as quiet. Clicking a host or device name opens its messages for the last 15 minutes; the time range can then be changed as usual. A click on a column header sorts the list by that column (again: reverse order); the order lasts until the page is reloaded, which shows the hosts most recently seen first.
- **Service:** status, version and health checks of the syslog service (`SYSLOG_SERVICE_URL`) and the state of the MQTT broker (`MQTT_BROKER`); the page refreshes every 30 seconds while the tab is visible.

On the list pages (*Messages*, *Live*, *Hosts*) the page keeps the window height and only the table scrolls, with a sticky header row; on *Messages* and *Live* it also scrolls horizontally so every message is shown whole (up to 2,000 characters, the detail page shows all); below 45rem (720 px) the page scrolls as a whole. Below 56.25rem (900 px, iPad in portrait) facility, tag and device form a second line below the message; below 45rem every message is a block (time, host, severity; the message; facility and tag). In the live view a tap on a message shows its whole text in the row. Below 75rem (1200 px) all controls are at least 44 px high for touch.

The app shell is TasmoFleet's (design v2, [responsive-web-gui.md](../docs/requirements/responsive-web-gui.md) section 4.1): a top bar with the five pages and a user menu at its right end (name and role, the theme *Light / Dark / Auto*, *Sign out*; without Keycloak the *No sign-in* notice and its explanation). *Auto* follows the system setting; *Light* and *Dark* are kept in the browser. There is no sidebar, so the tables use the full width up to 2400 px (wider than TasmoFleet's 1640 px, decision D-18). Below 45rem (720 px) the header shows a menu button, the name of the area and the avatar, as in TasmoFleet: the menu button opens a drawer with the pages, the theme and *Sign out*, the avatar the account sheet; without JavaScript the pages stay in a second header row that scrolls sideways. Only pages below the top level show a breadcrumb trail (*Messages / #id*, leading back to the list as it was filtered).

Every page has a status bar at the bottom, as in TasmoFleet: state and version of the syslog service (links to the service page), size and number of messages of the database, the time zone and the viewer version. Service and database load after the page and refresh every 30 seconds while the tab is visible.

Sign-in with Keycloak (single sign-on as in the PMSS API Tester): only users with the client role `syslog-viewer` see messages. Without Keycloak configuration the viewer runs open and says so in the user menu; see [Sign-in](#sign-in-keycloak).

## Run

The viewer is part of the Compose file of the repository, as opt-in profile:

```bash
# .env: SYSLOG_DB_ENABLED=true, HEALTH_HOST=0.0.0.0 (for the service status card)
docker compose --profile viewer up -d
# http://<host>:8090
```

Image: `ghcr.io/noschvie/phylax-syslog-viewer:<tag>`, same tags as the service image (`latest`, `main`, release `2026.12.01.5`, …); `IMAGE_TAG` in `.env` selects the version of both, `linux/amd64` and `linux/arm64`. Distroless, runs as non-root, built-in health check (`/phylax-syslog-viewer healthcheck`).

## Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `HTTP_ADDR` | `:8090` | Listen address |
| `DB_PATH` | `/var/lib/phylax/syslog.db` | Message database written by the service; opened read-only |
| `SYSLOG_SERVICE_URL` | (empty) | Base URL of the service's health endpoint, e.g. `http://phylax-syslog:8091`. Empty: no service status on the overview |
| `TZ` | `UTC` | Time zone of all times shown (Compose passes the `TZ` of `.env`) |
| `LIVE_POLL_INTERVAL` | `1s` | How often the live view reads new messages (Go duration, 100ms to 1m) |
| `HOST_QUIET_AFTER` | `24h` | Hosts without a message for this long are marked as quiet (Go duration) |
| `BASE_PATH` | (empty) | Path prefix when a reverse proxy publishes the viewer below a path, e.g. `/syslog` for `https://server.example.com/syslog/`. Empty: the viewer is at the root. Leading and trailing slashes are optional. See [Below a path (BASE_PATH)](#below-a-path-base_path) |
| `MQTT_BROKER` | (empty) | MQTT broker with the Tasmota discovery messages: host name or URL (`mqtt://host:1883`, `mqtts://host:8883`). Adds a **Device** column with the device name next to the host. Empty: no column. See [Device names](#device-names-tasmota-discovery-via-mqtt) |
| `MQTT_PORT` | `1883`, `8883` with `mqtts://` | Port when `MQTT_BROKER` contains none |
| `MQTT_USERNAME`, `MQTT_PASSWORD` | (empty) | Broker credentials |
| `MQTT_CLIENT_ID` | `phylax-syslog-viewer-<random>` | Must be unique per broker |
| `OIDC_ISSUER_URL` | (empty) | Realm URL as the browser sees it, e.g. `https://keycloak.example.org/realms/Tasmofleet`. Empty: **no sign-in** |
| `OIDC_INTERNAL_URL` | (empty) | Optional: the same realm as the container reaches it (e.g. `http://keycloak:8080/realms/Tasmofleet` in the same Docker network) |
| `OIDC_CLIENT_ID` | `phylax-syslog-viewer` | Confidential client of the viewer |
| `OIDC_CLIENT_SECRET` | (empty) | Client secret; required with `OIDC_ISSUER_URL` |
| `OIDC_CALLBACK_URL` | `http://localhost:8090` + `BASE_PATH` + `/auth/callback` | Public URL of the viewer (including `BASE_PATH`) + `/auth/callback`. The viewer refuses to start when it does not end in `BASE_PATH/auth/callback` |
| `OIDC_COOKIE_SECURE` | `true` | Session cookie only over HTTPS; `false` only for plain-HTTP tests |
| `OIDC_REQUIRED_ROLE` | `syslog-viewer` | Client role of `OIDC_CLIENT_ID` that grants access |
| `SERVICE_API_TOKEN` | (empty) | Shared secret of the service's delete routes, the same value as in the service. Together with sign-in and `SYSLOG_SERVICE_URL` it enables deleting hosts, see [Deleting hosts](#deleting-hosts). Empty: no delete button |

The container must run with the same UID/GID as the service (Compose: `USER_ID`/`GROUP_ID`): SQLite readers of a WAL database need write access to the `-shm` file. The database itself is opened with `mode=ro` and `query_only`; the viewer never writes.

When the database does not exist yet or has an unknown schema, the pages show a notice and `/healthz` answers 503 (the container becomes unhealthy, but keeps running and recovers as soon as the database appears).

## Device names (Tasmota discovery via MQTT)

Syslog only carries the hostname, e.g. `tasmota-9FBF00-7936`. With `MQTT_BROKER` the message list, the live view, the hosts page and the context table of the detail page show the readable name in a **Device** column after the host, e.g. *Top 24 Raumklima, SCD41*; the overview shows it below the host in *Most active hosts*; the detail page adds a *Device* field with address and firmware. Below 56.25rem (900 px) the column gives way to the second line below the message (the detail page still shows the device).

The viewer subscribes to `tasmota/discovery/+/config` and never publishes. Tasmota devices announce themselves there with a retained message, so the names of all devices, also of those that are offline, are known shortly after the start:

| Field | Meaning |
| --- | --- |
| `hn` | Hostname as in the syslog messages, required; compared case-insensitively |
| `dn` | Name shown in the column (Tasmota: *Device name*) |
| `ip` | Finds messages whose hostname could not be parsed (the service then stores the sender address as host) and messages whose sender has this address |
| `sw` | Firmware, shown on the detail page |

Requirements:

- Tasmota discovery is active on the devices: `SetOption19 0`.
- The broker supports MQTT 5 (Mosquitto 1.6 or newer, EMQX).
- The broker user may read `tasmota/discovery/+/config`. With missing read access some brokers accept the subscription and deliver nothing: the column then stays empty without an error in the log, and the service page shows *No devices*.
- With `mqtts://` the broker certificate must be valid for a public CA.

```bash
# .env
MQTT_BROKER=mqtt.example.com
MQTT_USERNAME=phylax-viewer
MQTT_PASSWORD=...
```

Behaviour:

- Lookup order: hostname, then sender address, then the hostname as address.
- New devices and changed names take effect without a restart: pages show them on the next load, the live view in new rows. Deleting the retained message removes the device; if that happens while the viewer is not connected, it takes effect after a restart.
- An address announced by several hosts (e.g. an outdated message after a DHCP change) is not used, so no wrong name is shown. Of several devices with the same hostname the last message wins (warning in the log).
- Invalid messages are logged as a warning and skipped.
- Without a broker connection the viewer works as usual and retries every 5 seconds; names already known stay. `/healthz` does not depend on the broker.
- The tile *MQTT broker* on the service page shows the state of the connection with the broker address and the time of the last change, never the credentials: *Connected* with the number of devices, *No devices* (read access or `SetOption19`), *Subscription failed*, *Disconnected* with the last error, *Connecting* or *Not configured*.
- The column is shown as soon as `MQTT_BROKER` is set, also while no device is known.

The former device file (`DEVICES_FILE`) is no longer supported; the viewer logs a warning when the variable is still set.

## Deleting hosts

The *Hosts* page has a delete button per host when all of these hold; otherwise neither the button nor the dialog is shown and `POST /api/delete-host` answers 404:

- sign-in is enabled (`OIDC_ISSUER_URL`): the request needs the session and its CSRF token, so without sign-in nobody can delete;
- `SYSLOG_SERVICE_URL` is set and the service is reachable (`HEALTH_HOST=0.0.0.0` in the service);
- `SERVICE_API_TOKEN` is set in viewer **and** service to the same value (e.g. `openssl rand -hex 32` in `.env`; both Compose files pass it to both containers).

The dialog shows the host's details and offers *Delete messages* (messages and log files; the host and its counts in the daily chart stay) or *Remove host completely* (also the host entry and its counts in the daily chart, preselected). The result appears as a notice in the lower right corner, and the list reloads. Every user with the `syslog-viewer` role may delete; the viewer logs each deletion with the user.

## Endpoints

All paths below are relative to `BASE_PATH`: with `BASE_PATH=/syslog` the overview is `/syslog/` and the message list `/syslog/messages`. Requests outside the base path get 404; `/syslog` redirects to `/syslog/`.

| Path | Description |
| --- | --- |
| `/` | Overview |
| `/messages` | Message list. Query: `range` (`15m`, `1h`, `24h`, `7d`, `all`, or a day `YYYY-MM-DD` in `TZ`, as linked from the messages per day), `host`, `sev` (0-7, this severity or worse), `fac`, `tag`, `q` (full text, every word as prefix), `before`/`after` (paging) |
| `/messages/{id}` | Message detail with context; 404 when retention has deleted the message |
| `/hosts` | Host list |
| `/api/delete-host` | POST (form `csrf_token`, `hostname`, `variant` = `deleteMessages` or `removeHost`): forwards a deletion to the service and answers JSON; 404 when deleting is not enabled, see [Deleting hosts](#deleting-hosts) |
| `/api/host-deletions` | GET: session-protected proxy of retained deletion jobs keyed by hostname; `state=running` filters running jobs |
| `/api/host-deletion` | GET with `hostname`: session-protected status for polling one job; 204 if no job exists |
| `/live` | Live view. Query: `host`, `sev`, `q` (every word must occur in message, tag or host name) |
| `/live/stream` | Server-sent events for the live view (same query); one event per message with the rendered table row and the message id |
| `/healthz` | JSON `{"status":"ok"\|"fail", …}`, 503 when the database cannot be read (no sign-in needed). With `BASE_PATH` also at the root `/healthz`, so the Docker health check stays the same |
| `/auth/login`, `/auth/callback`, `/auth/logout` | Sign-in with Keycloak; logout is a POST with CSRF token |
| `/static/…` | CSS, fonts, htmx |

All responses carry a strict Content Security Policy (no inline scripts or styles; `form-action` also allows the Keycloak origin for the logout redirect), `X-Frame-Options: DENY`, `nosniff` and `Referrer-Policy: same-origin`.

## Sign-in (Keycloak)

The viewer signs users in like the PMSS API Tester: realm `Tasmofleet`, authorization code flow with PKCE, a confidential client, a server-side session (8 hours, in memory: a restart of the viewer signs everybody out), CSRF protection for the logout. The TasmoFleet login theme applies because the login page is Keycloak's. Pages and the live stream need a session whose **access token** carried the client role; `/healthz` and `/static/` do not.

| Situation | Answer |
| --- | --- |
| Not signed in | Sign-in page (401) with "Sign in with Keycloak"; afterwards the browser returns to the requested page |
| Signed in without the role | "Access denied" (403) naming the missing role, with sign-out |
| Signed in with the role | Pages; user name and "Sign out" in the top bar |
| Sign-out | Ends the viewer session and, via Keycloak's end-session endpoint (`id_token_hint`), the Keycloak session |

### Set up Keycloak

1. **Client** (realm `Tasmofleet` → Clients → Create client): type *OpenID Connect*, client ID `phylax-syslog-viewer`; *Client authentication* **on** (confidential), *Standard flow* on, *Direct access grants* off.
2. **URLs** of the client:
   - Valid redirect URIs: `https://syslog.example.org/auth/callback` (exactly `OIDC_CALLBACK_URL`)
   - Valid post logout redirect URIs: `https://syslog.example.org/`
   - Web origins: `https://syslog.example.org`
3. **Secret:** Credentials tab → client secret → `OIDC_CLIENT_SECRET` in `.env`.
4. **Role:** Roles tab of the client → *Create role* `syslog-viewer`.
5. **Assign** the role to users or, better, to a group (Groups → *Role mapping* → *Assign role* → filter by clients → `phylax-syslog-viewer syslog-viewer`).
6. Keep the default client scope **`roles`** assigned to the client: it writes `resource_access.phylax-syslog-viewer.roles` into the access token, which the viewer checks (together with `azp`).

`.env` of the viewer (or the Compose file):

```bash
OIDC_ISSUER_URL=https://keycloak.example.org/realms/Tasmofleet
OIDC_CLIENT_SECRET=<secret from step 3>
OIDC_CALLBACK_URL=https://syslog.example.org/auth/callback
# only if the container cannot reach the public Keycloak URL:
# OIDC_INTERNAL_URL=http://keycloak:8080/realms/Tasmofleet
```

Behind Nginx Proxy Manager: one proxy host for the viewer with HTTPS (the session cookie is `Secure`), *Websockets support* not needed, but buffering must stay off for `/live/stream` (the viewer sends `X-Accel-Buffering: no`). Keycloak must name its public URL as issuer (`KC_HOSTNAME`), otherwise the viewer rejects the metadata with an issuer mismatch.

Without `OIDC_ISSUER_URL` the viewer starts without sign-in, logs a warning and shows **No sign-in** in the top bar: use that only for tests or in a trusted network.

### Below a path (BASE_PATH)

The viewer can share a host name with other applications, e.g. `https://server.example.com/syslog/`. Set `BASE_PATH=/syslog`; all links, assets, forms, the live stream and redirects then use `/syslog/…`, the session cookie has the path `/syslog` and the state cookie `/syslog/auth`. The proxy must pass the path **unchanged** (no rewrite, no stripping of `/syslog`). The viewer builds its URLs from `BASE_PATH` and `OIDC_CALLBACK_URL` only and ignores `X-Forwarded-*` headers.

Keycloak client URLs for this example:

- Valid redirect URIs: `https://server.example.com/syslog/auth/callback` (exactly `OIDC_CALLBACK_URL`)
- Valid post logout redirect URIs: `https://server.example.com/syslog/`
- Web origins: `https://server.example.com`

Nginx Proxy Manager setup: [docs/deployment.md](../docs/deployment.md#below-a-path-of-an-existing-host).

## Development

Requirements: Go 1.26 or later.

```bash
# once: contract fixture written by the service's database writer
(cd service && go run ./cmd/create-fixture-db)     # → build/fixture/syslog.db

cd viewer
go generate ./...          # templ → *_templ.go (commit the output)
go test -race ./...
go run ./cmd/phylax-syslog-viewer   # DB_PATH=../build/fixture/syslog.db
```

| Path | Content |
| --- | --- |
| `cmd/phylax-syslog-viewer/` | Entry point, `version` and `healthcheck` subcommands, graceful shutdown |
| `internal/config/` | Environment variables |
| `internal/store/` | Read-only database access, schema check, queries (keyset paging, FTS5) |
| `internal/service/` | Client for the service's `/health` |
| `internal/live/` | Live view: one poller for all browsers, fan-out, filter |
| `internal/auth/` | Keycloak sign-in: PKCE flow, token and role checks, sessions, logout; `authtest/` is the provider test double |
| `internal/web/` | Handlers, templ templates, view models, server-sent events, sign-in pages, `static/` |
| `e2e/` | Playwright browser tests with a Keycloak test double, `seed/` prepares the test database |

Rules:

- The schema is the contract in [../docs/database.md](../docs/database.md). The store tests run against the fixture database, so a schema change in the service that breaks the viewer fails CI.
- `static/app.css` is the stylesheet of the PMSS API Tester (commit 9672ded) with the shell and the neutral colours of TasmoFleet design v2 (commit 7431709), plus a "Viewer components" section. Font sizes only through the type tokens; `typography_test.go` checks this and that templates have no `style` attributes. Media queries use only the rem breakpoints of the requirements (section 3.1); `shell_test.go` checks this.
- Search texts are user input and are never logged.

## Live view

One poller per viewer process reads `WHERE id > last` every `LIVE_POLL_INTERVAL` and hands new messages to all open live views; each applies its own filter in memory. The number of database queries does not grow with the number of browsers. Without open live views the poller only follows the newest id (an index lookup).

A new connection starts with the matching messages among the latest 200. Every event carries the message id; after a lost connection the browser reconnects (3 s) and sends the last id (`Last-Event-ID`), and the stream continues from there without gaps. A browser that falls far behind is disconnected and catches up the same way. When the page itself opens the stream again (back/forward cache, a tab that becomes visible, *Reconnect*) it passes its newest id as `?after=`. After a gap of more than 200 messages the stream starts with the latest 200 instead. At most 100 live views can be open at the same time.

Behind a reverse proxy (Nginx Proxy Manager), buffering must be off for `/live/stream`; the viewer sends `X-Accel-Buffering: no`, which nginx honours. A comment line every 15 s keeps idle connections open.

CI (`test.yml`): job `viewer` runs `go mod tidy -diff`, generated templates up to date, `gofmt`, `go vet`, `go test -race`, build; job `viewer-e2e` runs the Playwright flows ([e2e/README.md](e2e/README.md)). The visual regression tests run only in a pinned container and are not part of CI; how to create and update their baselines is described in [e2e/README.md – Visual regression tests](e2e/README.md#visual-regression-tests).

The sign-in is tested against `internal/auth/authtest`, a small OpenID Connect provider that signs real RS256 tokens with Keycloak's claims (role present or missing, token for another client, wrong nonce, foreign state, CSRF on logout).

## License

Copyright (C) 2026 Noschvie. AGPL-3.0-or-later, see [../LICENSE](../LICENSE). Bundled: Geist fonts (SIL OFL 1.1, `static/geist-OFL.txt`), htmx (Zero-Clause BSD, `static/HTMX-LICENSE.txt`).
