// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Visual regression tests. Fonts and rendering differ between systems, so
// they only run in the pinned Playwright container (Dockerfile in this
// folder, see README.md).
const { test, expect } = require('@playwright/test');
const { signIn, nav } = require('./helpers');

// stylePath injects a <style> element, which the viewer's Content Security
// Policy blocks. The flow tests check the CSP; the screenshots bypass it.
test.use({ bypassCSP: true });

test.beforeAll(() => {
  if (process.env.E2E_VISUAL_CONTAINER !== '1' || process.platform !== 'linux') {
    throw new Error(
      'Visual tests must run in the pinned Playwright container (see e2e/README.md).',
    );
  }
});

// Times move with every run; visual.css hides them (and the chart, whose
// bars depend on the hour of the run) without changing the layout.
const options = (extra = {}) => ({
  animations: 'disabled',
  stylePath: require('node:path').join(__dirname, 'visual.css'),
  ...extra,
});

// The service and database segments of the status bar load after the page;
// the screenshot waits for them, so it never shows the placeholder.
async function screenshot(page, name, extra) {
  await expect(page.locator('.status-live[data-refresh]')).toHaveCount(1);
  await expect(page).toHaveScreenshot(name, options(extra));
}

for (const theme of ['light', 'dark']) {
  test.describe(theme, () => {
    test.beforeEach(async ({ page }) => {
      await page.addInitScript(
        (value) => localStorage.setItem('phylax-syslog-theme', value),
        theme,
      );
      await page.goto('/');
      await signIn(page);
      await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
      await page.evaluate(() => document.fonts.ready);
    });

    test('overview', async ({ page }) => {
      await screenshot(page, `overview-${theme}.png`);
    });

    // iPad portrait: the messages per day below the messages per hour.
    test('overview on iPad portrait', async ({ page }) => {
      await page.setViewportSize({ width: 768, height: 1024 });
      await screenshot(page, `overview-ipad-${theme}.png`, { fullPage: true });
    });

    test('messages', async ({ page }) => {
      await nav(page, 'Messages').click();
      await expect(page.locator('.message-table tbody tr')).toHaveCount(12); // last 24 hours
      await screenshot(page, `messages-${theme}.png`);
    });

    test('message detail', async ({ page }) => {
      await page.goto('/messages/10');
      await expect(page.locator('.message-full')).toBeVisible();
      await screenshot(page, `detail-${theme}.png`, { fullPage: true });
    });

    test('live', async ({ page }) => {
      await nav(page, 'Live').click();
      await expect(page.locator('[data-live-status-text]')).toHaveText('Live');
      await expect(page.locator('[data-live-rows] tr')).toHaveCount(14);
      await screenshot(page, `live-${theme}.png`);
    });

    test('service', async ({ page }) => {
      await nav(page, 'Service').click();
      await expect(page.locator('.check-list li')).toHaveCount(4);
      await screenshot(page, `service-${theme}.png`);
    });

    test('hosts', async ({ page }) => {
      await nav(page, 'Hosts').click();
      await expect(page.locator('.host-table tbody tr')).toHaveCount(6);
      await screenshot(page, `hosts-${theme}.png`);
    });
  });
}

test('sign-in page', async ({ browser }) => {
  const page = await browser.newPage();
  await page.addInitScript(() => localStorage.setItem('phylax-syslog-theme', 'light'));
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
  await page.evaluate(() => document.fonts.ready);
  await expect(page).toHaveScreenshot('sign-in.png', options());
  await page.close();
});
