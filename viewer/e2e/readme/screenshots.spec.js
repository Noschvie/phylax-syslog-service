// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

const path = require('node:path');
const { test, expect } = require('@playwright/test');
const { signIn } = require('../helpers');

const images = path.resolve(__dirname, '..', '..', '..', 'docs', 'images');

const shots = [
  { name: 'viewer-messages-light', url: '/messages', scheme: 'light', size: [1280, 720] },
  { name: 'viewer-messages-dark', url: '/messages', scheme: 'dark', size: [1280, 720] },
  { name: 'viewer-overview', url: '/', scheme: 'light', size: [1280, 628] },
  { name: 'viewer-hosts', url: '/hosts', scheme: 'light', size: [1280, 800] },
  { name: 'viewer-live-dark', url: '/live', scheme: 'dark', size: [1280, 800] },
  { name: 'viewer-phone', url: '/messages', scheme: 'light', size: [375, 780] },
];

for (const { name, url, scheme, size } of shots) {
  test(name, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' });
    await page.setViewportSize({ width: size[0], height: size[1] });
    await page.goto(url);
    await signIn(page);
    await expect(page.locator('main')).toContainText('Garden Pump');
    if (url === '/live') await expect(page.locator('[data-live-status]')).toContainText('Live');
    // The live part of the status bar loads after the page.
    await expect(page.locator('footer.status-bar')).toContainText('Healthy');
    await page.evaluate(() => document.fonts.ready);
    await page.screenshot({ path: path.join(images, `${name}.png`) });
  });
}
