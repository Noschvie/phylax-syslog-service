# Browser tests of the Phylax Syslog Viewer

Playwright tests as in the PMSS API Tester: the viewer runs against a **Keycloak test double** (`mock-oidc.js`, not a Keycloak implementation) and a copy of the contract fixture database whose times are moved to "now" (`seed/`).

| File | Content |
| --- | --- |
| `flows.spec.js` | Sign-in and return to the requested page, navigation (htmx), filters, detail, hosts (sorting by column), status bar and service page, messages per day (beside the 24 h chart on desktop, below it on iPad portrait; table; a click on a bar opens the day with as many messages as the bar counts), live view (new messages, pause, filter), user without the client role, sign-out including the Keycloak session, theme; every flow fails on console errors or CSP violations |
| `base-path.spec.js` | The viewer with `BASE_PATH=/syslog` behind `base-path-proxy.js`: sign-in and return, cookie path, navigation, filters, detail, assets and fonts, live view with filter, sign-out; fails on any request outside `/syslog/` and on console errors |
| `responsive.spec.js` | Responsive overview panel layout and open daily table across breakpoints; responsive web GUI v0.5: secondary line on the iPad in portrait, stacked messages on a phone, inline expansion in the live view, touch targets of at least 44 px (375, 820, 1180 px), theme before the first paint, colour contrast with axe-core in both themes, phone header with drawer and account sheet, phone without JavaScript |
| `tags-per-host.spec.js` | Tags per host on the hosts page (#183): label for one tag, disclosure with tag rows (mouse, Enter, Space), stored expansion, sorting keeps the tag rows with their host, *+n more* after ten tags and focus on the first revealed tag, link to the messages of a host and tag, `tag=-` for messages without tag, phone layout (count and age below the tag, 44 px hit areas), contrast of the expanded rows with axe-core and `contrast.js` in both themes; runs after `flows` and `responsive`, as it adds a host with twelve tags |
| `live-recovery.spec.js` | Live view recovery: refused stream with *Reconnect*, tab visible again, navigation away and back, back/forward cache, paused counter at its cap, burst of 1,000 messages in 10 s (no long task over 200 ms, F-2) |
| `visual.spec.js` | Screenshots of overview, messages, detail, live, service, hosts and the open menu in light and dark, and of the sign-in page, in the seven `visual-*` projects (see below); they wait until the status bar has loaded |
| `mock-oidc.js` | Keycloak test double on `127.0.0.1:4174`: users `alice` (role `syslog-viewer`) and `bob` (no role), password `test-password`; `/test/messages` adds a message for the live view (optional field `tag`), `/test/burst` many over some seconds; `/test/service/health` stands in for the health report of the syslog service (`SYSLOG_SERVICE_URL`, degraded with four checks) |
| `start-app.js` | Prepares the database, builds the viewer once and starts it twice with sign-in, after the MQTT broker: at the root on `127.0.0.1:4173` and with `BASE_PATH=/syslog` on `127.0.0.1:4175` |
| `base-path-proxy.js` | Reverse proxy on `127.0.0.1:4176` like a Nginx Proxy Manager location `/syslog/`: forwards `/syslog/…` unchanged to `4175`, answers everything else itself (404), streams the live view, and sends misleading `X-Forwarded-*` headers the viewer must ignore |
| `broker/`, `discovery.json` | Go tool: MQTT broker on `127.0.0.1:4177` with the Tasmota discovery messages of `discovery.json` (topic → message) as retained messages, for the device names of two fixture hosts |
| `readme/` | Screenshots of the main README, not a test, see [README screenshots](#readme-screenshots) |
| `seed/` | Go tool: `prepare` copies the fixture and moves its times (the buckets of `message_stats_history`, which has no update trigger, by whole hours to the hour of the moved newest message), `insert` adds a message (optional sixth argument: its tag, default `e2e`; also kept in `host_tags`), `burst` many over some seconds |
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

Fonts and anti-aliasing differ between systems, so the screenshots are only taken and compared in the **pinned container** (`Dockerfile`: Playwright 1.66.1 with Chromium and WebKit, Go 1.27, Node.js 26, time zone UTC). Outside the container the `visual-*` projects stop at once (`E2E_VISUAL_CONTAINER`), and CI does not run them; CI runs only the flows.

The screenshots are stable by construction: the test database is the contract fixture, the service health report comes from the test double (degraded, four checks), animations are off, every screenshot waits until the status bar has loaded, and values that change with every run (times, chart, status bar details, versions) are hidden by `visual.css`.

### Projects and baselines

The tests run in one project per reference viewport of [responsive-web-gui.md](../../docs/requirements/responsive-web-gui.md) (section 3), the iPad viewports also in WebKit:

| Project | Browser | Viewport |
| --- | --- | --- |
| `visual-desktop` | Chromium | 1920 × 1080 |
| `visual-laptop` | Chromium | 1366 × 768 |
| `visual-ipad-landscape` | Chromium | 1180 × 820 |
| `visual-ipad-portrait` | Chromium | 820 × 1180 |
| `visual-phone` | Chromium | 375 × 812 |
| `visual-ipad-landscape-webkit` | WebKit, touch | 1180 × 820 |
| `visual-ipad-portrait-webkit` | WebKit, touch | 820 × 1180 |

Each project takes `overview`, `messages`, `detail` (full page), `live`, `service`, `hosts` and `menu` (the user menu open, on the phone the drawer) in `-light` and `-dark`, and `sign-in`: 15 images per project, 105 in all. The baselines live in `visual.spec.js-snapshots/` and are committed; file names are `<name>-<project>-linux.png`, e.g. `messages-dark-visual-ipad-portrait-webkit-linux.png`.

As long as no baselines are committed, a run without `--update-snapshots` fails with *A snapshot doesn't exist*.

### Create or update the baselines

Requirements: Docker and a clean checkout of the branch whose look the baselines should show (usually `main` after a merged GUI change).

```bash
# 1. Repository root, up to date, on a new branch for the baselines
git switch main && git pull
git switch -c test/viewer-visual-baselines

# 2. Build the pinned container (again after changes to Dockerfile or package-lock.json)
docker build -t phylax-viewer-e2e -f viewer/e2e/Dockerfile viewer/e2e

# 3. Write the baselines: missing images are written, differing ones rewritten,
#    unchanged ones kept (only some pages: append e.g. -g "messages")
docker run --rm --ipc=host --user "$(id -u):$(id -g)" -v "$PWD":/work phylax-viewer-e2e --update-snapshots

# 4. Check that the images are stable: the comparison must pass, also when
#    run again a few minutes later (times in the database move with every run)
docker run --rm --ipc=host --user "$(id -u):$(id -g)" -v "$PWD":/work phylax-viewer-e2e
```

**Branch left from an earlier run.** If step 1 fails with *a branch named 'test/viewer-visual-baselines' already exists*, the local branch of an earlier run is still there. Check whether it holds anything that is not in `main`:

```bash
git fetch -p
git log --oneline main..test/viewer-visual-baselines         # commits not in main
git diff --stat main...test/viewer-visual-baselines          # their changes
```

- Nothing listed: delete it (`-d` refuses if something is not merged) and start step 1 again: `git branch -d test/viewer-visual-baselines`.
- Commits listed, but no changes in the diff (the earlier pull request was squashed or rebased): delete it with `git branch -D test/viewer-visual-baselines`.
- Changes that are not in `main`: unfinished work. Keep the branch and use another name for this run, e.g. `test/viewer-visual-baselines-<topic>`.

After the pull request of step 6 is merged, delete the local branch (`git branch -d test/viewer-visual-baselines`), so the next run starts clean.

**File ownership.** `--user "$(id -u):$(id -g)"` runs the container with your user and group, so everything it writes into the mounted checkout belongs to you:

| Path | Written by |
| --- | --- |
| `node_modules/` | `npm ci` in the repository root (entrypoint) |
| `build/fixture/` | `npm run fixture:db` |
| `viewer/e2e/visual.spec.js-snapshots/` | `--update-snapshots` |
| `viewer/e2e/test-results/` | every failing screenshot (expected, actual, diff, trace) |

The image sets `HOME=/tmp`, so npm, Go and the browsers keep their caches inside the container, which `--rm` removes.

Without `--user` the container runs as `root` and these files belong to `root` on the host: they get in the way of `git add`, `git switch`, `git restore` and of deleting them, and the next run with `--user` fails because `npm ci` cannot remove `node_modules/`. Take them back once:

```bash
sudo chown -R "$(id -u):$(id -g)" .
```

Remove the results of an earlier run before a new comparison, so they do not mix:

```bash
rm -rf viewer/e2e/test-results
```

`git status` must not show images you did not mean to write (for example from an aborted run) before committing.

5. **Review every new or changed image** before committing, e.g. with `git status` and an image viewer, or `git difftool` for changed files. Check light and dark: nothing cut off, the status bar at the bottom, the list pages filling the window with only the table scrolling, no error notices, no placeholder (`…`) in the status bar.

6. Commit only the images and open a pull request to `main`:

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
docker run --rm --ipc=host --user "$(id -u):$(id -g)" -v "$PWD":/work phylax-viewer-e2e
```

On a difference the test fails and writes, per screenshot, the expected image, the actual image and a diff image (`*-expected.png`, `*-actual.png`, `*-diff.png`) and a trace to `viewer/e2e/test-results/`. If the change is intended, write new baselines as above; otherwise fix the layout. `test-results/` is not committed.

## README screenshots

The images in `docs/images/` show the viewer with invented data: ten hosts with 14 days of messages (`seed/demo.go`) and Tasmota device names (`readme/discovery.json`). Repeat them after visible UI changes, look at them and commit them:

```bash
npm run fixture:db          # in the repository root, once
cd viewer/e2e
npm ci && npx playwright install chromium
npm run readme:screenshots
```

Never replace them by screenshots of a real installation: messages contain host names, addresses and user names.
