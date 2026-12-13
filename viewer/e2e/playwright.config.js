// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Browser tests of the Phylax Syslog Viewer, as in the PMSS API Tester:
// the viewer (go run) against a Keycloak test double and a copy of the
// contract fixture database. See README.md in this folder.
const { defineConfig } = require('@playwright/test');

// Readiness probes must not go through an inherited HTTP proxy.
for (const name of ['NO_PROXY', 'no_proxy']) {
  process.env[name] = [process.env[name], '127.0.0.1', 'localhost'].filter(Boolean).join(',');
}

module.exports = defineConfig({
  testDir: '.',
  fullyParallel: false,
  workers: 1,
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 10_000 },
  use: {
    baseURL: 'http://127.0.0.1:4173',
    browserName: 'chromium',
    viewport: { width: 1440, height: 900 },
    deviceScaleFactor: 1,
    colorScheme: 'light',
    locale: 'en-US',
    timezoneId: 'UTC',
    reducedMotion: 'reduce',
    trace: 'retain-on-failure',
    // Optional: a locally installed Chrome instead of Playwright's Chromium.
    launchOptions: process.env.E2E_CHROMIUM_PATH
      ? { executablePath: process.env.E2E_CHROMIUM_PATH }
      : {},
  },
  projects: [
    {
      name: 'chromium',
      testMatch: [
        '**/flows.spec.js',
        '**/responsive.spec.js',
        '**/live-recovery.spec.js',
        '**/tags-per-host.spec.js',
        '**/wcag-contrast.spec.js',
      ],
    },
    // Visual regression tests, only in the pinned container (README.md): the
    // reference viewports of docs/requirements/responsive-web-gui-v0.5.md,
    // the iPad viewports also in WebKit (touch, not mobile).
    ...[
      ['visual-desktop', 1920, 1080],
      ['visual-laptop', 1366, 768],
      ['visual-ipad-landscape', 1180, 820],
      ['visual-ipad-portrait', 820, 1180],
      ['visual-phone', 375, 812],
    ].map(([name, width, height]) => ({
      name,
      testMatch: '**/visual.spec.js',
      use: { viewport: { width, height } },
    })),
    ...[
      ['visual-ipad-landscape-webkit', 1180, 820],
      ['visual-ipad-portrait-webkit', 820, 1180],
    ].map(([name, width, height]) => ({
      name,
      testMatch: '**/visual.spec.js',
      use: {
        browserName: 'webkit',
        viewport: { width, height },
        hasTouch: true,
        isMobile: false,
        launchOptions: {},
      },
    })),
    // The viewer with BASE_PATH=/syslog behind base-path-proxy.js.
    { name: 'base-path', testMatch: '**/base-path.spec.js' },
  ],
  webServer: [
    {
      command: 'node mock-oidc.js',
      url: 'http://127.0.0.1:4174/test/health',
      reuseExistingServer: false,
      timeout: 30_000,
    },
    {
      command: 'node start-app.js',
      url: 'http://127.0.0.1:4173/healthz',
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      // Ready once the second viewer answers through the proxy.
      command: 'node base-path-proxy.js',
      url: 'http://127.0.0.1:4176/syslog/healthz',
      reuseExistingServer: false,
      timeout: 180_000,
    },
  ],
});
