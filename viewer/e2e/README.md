# Browser tests of the Phylax Syslog Viewer

Playwright tests as in the PMSS API Tester: the viewer runs against a **Keycloak test double** (`mock-oidc.js`, not a Keycloak implementation) and a copy of the contract fixture database whose times are moved to "now" (`seed/`).

| File | Content |
| --- | --- |
| `flows.spec.js` | Sign-in and return to the requested page, navigation (htmx), filters, detail, hosts, status bar and service page, live view (new messages, pause, filter), user without the client role, sign-out including the Keycloak session, theme; every flow fails on console errors or CSP violations |
| `base-path.spec.js` | The viewer with `BASE_PATH=/syslog` behind `base-path-proxy.js`: sign-in and return, cookie path, navigation, filters, detail, assets and fonts, live view with filter, sign-out; fails on any request outside `/syslog/` and on console errors |
| `visual.spec.js` | Screenshots of overview, messages, detail, live, service and hosts in light and dark, and of the sign-in page; they wait until the status bar has loaded |
| `mock-oidc.js` | Keycloak test double on `127.0.0.1:4174`: users `alice` (role `syslog-viewer`) and `bob` (no role), password `test-password`; `/test/messages` adds a message for the live view; `/test/service/health` stands in for the health report of the syslog service (`SYSLOG_SERVICE_URL`, degraded with four checks) |
| `start-app.js` | Prepares the database, builds the viewer once and starts it twice with sign-in: at the root on `127.0.0.1:4173` and with `BASE_PATH=/syslog` on `127.0.0.1:4175` |
| `base-path-proxy.js` | Reverse proxy on `127.0.0.1:4176` like a Nginx Proxy Manager location `/syslog/`: forwards `/syslog/…` unchanged to `4175`, answers everything else itself (404), streams the live view, and sends misleading `X-Forwarded-*` headers the viewer must ignore |
| `seed/` | Go tool: `prepare` copies the fixture and moves its times, `insert` adds a message |
| `Dockerfile` | Pinned environment for the visual tests |

## Flows

Requirements: Go 1.26, Node.js 26, the fixture database.

```bash
npm ci && npm run fixture:db          # repository root
cd viewer/e2e
npm ci
npx playwright install chromium       # once
npm run test:e2e                      # projects chromium and base-path
```

With an installed Chrome instead of Playwright's Chromium: `E2E_CHROMIUM_PATH=/usr/bin/google-chrome npm run test:e2e`.

CI runs the flows in the job `viewer-e2e` (`.github/workflows/test.yml`) in the pinned Playwright container.

## Visual regression tests

Fonts and anti-aliasing differ between systems, so the screenshots are only compared in the pinned container (Playwright 1.56.1, Go 1.26, Node.js 26). Times that change with every run are hidden by `visual.css`; the layout stays the same. The baselines live in `visual.spec.js-snapshots/` and are committed.

```bash
# repository root
docker build -t phylax-viewer-e2e -f viewer/e2e/Dockerfile viewer/e2e
docker run --rm --ipc=host -v "$PWD":/work phylax-viewer-e2e                       # compare
docker run --rm --ipc=host -v "$PWD":/work phylax-viewer-e2e --update-snapshots    # new baselines
```

The container runs as root and writes `node_modules/` and `build/` into the checkout; afterwards `sudo chown -R "$(id -u):$(id -g)" .` if needed.

Update the baselines only after a deliberate change of the look, and review the new images before committing them.
