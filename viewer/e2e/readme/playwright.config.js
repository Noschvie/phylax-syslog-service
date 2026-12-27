// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Writes the screenshots of the main README (docs/images); see ../README.md.
const { defineConfig } = require('@playwright/test');
const base = require('../playwright.config');

module.exports = defineConfig({
  ...base,
  testDir: __dirname,
  outputDir: '../test-results',
  use: { ...base.use, deviceScaleFactor: 1.5, trace: 'off' },
  projects: [{ name: 'readme', testMatch: '**/screenshots.spec.js' }],
  webServer: [
    { ...base.webServer[0], command: 'node ../mock-oidc.js' },
    { ...base.webServer[1], command: 'node start-demo.js' },
  ],
});
