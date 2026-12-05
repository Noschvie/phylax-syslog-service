# Browser tests of the Phylax Syslog Viewer

Playwright tests as in the PMSS API Tester: the viewer runs against a **Keycloak test double** (`mock-oidc.js`, not a Keycloak implementation) and a copy of the contract fixture database whose times are moved to "now" (`seed/`).

| File | Content |
| --- | --- |
| `flows.spec.js` | Sign-in and return to the requested page, navigation (htmx), filters, detail, hosts (sorting by column), status bar and service page, messages per day (beside the 24 h chart on desktop, below it on iPad portrait; table; a click on a bar opens the day with as many messages as the bar counts), live view (new messages, pause, filter), user without the client role, sign-out including the Keycloak session, theme; every flow fails on console errors or CSP violations |
| `base-path.spec.js` | The viewer with `BASE_PATH=/syslog` behind `base-path-proxy.js`: sign-in and return, cookie path, navigation, filters, detail, assets and fonts, live view with filter, sign-out; fails on any request outside `/syslog/` and on console errors |
| `visual.spec.js` | Screenshots of overview (also iPad portrait), messages, detail, live, service and hosts in light and dark, and of the sign-in page; they wait until the status bar has loaded |
| `mock-oidc.js` | Keycloak test double on `127.0.0.1:4174`: users `alice` (role `syslog-viewer`) and `bob` (no role), password `test-password`; `/test/messages` adds a message for the live view; `/test/service/health` stands in for the health report of the syslog service (`SYSLOG_SERVICE_URL`, degraded with four checks) |
| `start-app.js` | Prepares the database, builds the viewer once and starts it twice with sign-in: at the root on `127.0.0.1:4173` and with `BASE_PATH=/syslog` on `127.0.0.1:4175` |
| `base-path-proxy.js` | Reverse proxy on `127.0.0.1:4176` like a Nginx Proxy Manager location `/syslog/`: forwards `/syslog/…` unchanged to `4175`, answers everything else itself (404), streams the live view, and sends misleading `X-Forwarded-*` headers the viewer must ignore |
| `seed/` | Go tool: `prepare` copies the fixture and moves its times (the buckets of `message_stats_history`, which has no update trigger, by whole hours to the hour of the moved newest message), `insert` adds a message |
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

`visual.spec.js` takes screenshots of every page and compares them with committed baselines, so an unintended change of the look shows up as a failing test.

Fonts and anti-aliasing differ between systems, so the screenshots are only taken and compared in the **pinned container** (`Dockerfile`: Playwright 1.56.1, Go 1.26, Node.js 26, viewport 1440 × 900, time zone UTC). Outside the container the project `visual` is skipped (`E2E_VISUAL_CONTAINER`), and CI does not run it; CI runs only the flows.

The screenshots are stable by construction: the test database is the contract fixture, the service health report comes from the test double (degraded, four checks), animations are off, every screenshot waits until the status bar has loaded, and values that change with every run (times, chart, status bar details, versions) are hidden by `visual.css`.

### Baselines

The baselines live in `visual.spec.js-snapshots/` and are committed. File names are `<name>-visual-linux.png`:

| Page | Files |
| --- | --- |
| Overview | `overview-light`, `overview-dark` |
| Overview, iPad portrait (768 × 1024, full page) | `overview-ipad-light`, `overview-ipad-dark` |
| Messages | `messages-light`, `messages-dark` |
| Message detail (full page) | `detail-light`, `detail-dark` |
| Live | `live-light`, `live-dark` |
| Service | `service-light`, `service-dark` |
| Hosts | `hosts-light`, `hosts-dark` |
| Sign-in | `sign-in` |

As long as no baselines are committed, a run without `--update-snapshots` fails with *A snapshot doesn't exist*.

### Create or update the baselines

Requirements: Docker and a clean checkout of the branch whose look the baselines should show (usually `development` after a merged GUI change).

```bash
# 1. Repository root, up to date, on a new branch for the baselines
git switch development && git pull
git switch -c test/viewer-visual-baselines

# 2. Build the pinned container (again after changes to Dockerfile or package-lock.json)
docker build -t phylax-viewer-e2e -f viewer/e2e/Dockerfile viewer/e2e

# 3. Write the baselines: missing images are written, differing ones rewritten,
#    unchanged ones kept (only some pages: append e.g. -g "messages")
docker run --rm --ipc=host -v "$PWD":/work phylax-viewer-e2e --update-snapshots

# 4. The container runs as root and writes node_modules/, build/ and the images
sudo chown -R "$(id -u):$(id -g)" .

# 5. Check that the images are stable: the comparison must pass
docker run --rm --ipc=host -v "$PWD":/work phylax-viewer-e2e
```

6. **Review every new or changed image** before committing, e.g. with `git status` and an image viewer, or `git difftool` for changed files. Check light and dark: nothing cut off, the status bar at the bottom, the list pages filling the window with only the table scrolling, no error notices, no placeholder (`…`) in the status bar.

7. Commit only the images and open a pull request to `development`:

```bash
git add viewer/e2e/visual.spec.js-snapshots
git commit -m "test(viewer): update visual regression baselines"
git push -u origin test/viewer-visual-baselines
```

Update the baselines only after a **deliberate** change of the look, in the same pull request as the change or right after it, for example:

- changes to templates (`*.templ`) or `app.css` that alter layout, spacing, colours or texts,
- a new page or a new screenshot in `visual.spec.js`,
- a new Playwright version or other fonts in the container: then rebuild the image and write **all** baselines again.

Changes of values that `visual.css` hides (times, counts in the status bar, versions) need no new baselines.

### Compare

```bash
docker run --rm --ipc=host -v "$PWD":/work phylax-viewer-e2e
```

On a difference the test fails and writes, per screenshot, the expected image, the actual image and a diff image (`*-expected.png`, `*-actual.png`, `*-diff.png`) and a trace to `viewer/e2e/test-results/`. If the change is intended, write new baselines as above; otherwise fix the layout. `test-results/` is not committed.
