// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// The viewer with BASE_PATH=/syslog behind base-path-proxy.js, like a Nginx
// Proxy Manager location on an existing host (requirements 4.6 and 7.1).
// Every flow fails when the browser requests anything outside /syslog/ on
// the proxy host, or on console errors (failed assets included).
const { test, expect } = require('@playwright/test');
const {
  watchConsole,
  signIn,
  addMessage,
  providerLogouts,
  serviceDeletions,
  clearServiceDeletions,
  deleteHost,
  nav,
  restoreHistory,
  signOut,
} = require('./helpers');

const host = 'http://127.0.0.1:4176';
const app = `${host}/syslog`;

// Requests of the page to the proxy host that are not below /syslog/.
function watchOutside(page) {
  const outside = [];
  page.on('request', (request) => {
    const url = new URL(request.url());
    if (url.origin === host && !url.pathname.startsWith('/syslog/')) outside.push(request.url());
  });
  return outside;
}

test('sign-in below /syslog returns to the requested page', async ({ page, context }) => {
  const problems = watchConsole(page);
  const outside = watchOutside(page);
  await page.goto(`${app}/messages?host=nas&range=all`);
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Sign in with Keycloak' })).toHaveAttribute(
    'href',
    '/syslog/auth/login?next=%2Fmessages%3Fhost%3Dnas%26range%3Dall',
  );

  await signIn(page, 'alice');
  await expect(page).toHaveURL(`${app}/messages?host=nas&range=all`);
  await expect(page.locator('.message-table tbody tr')).toHaveCount(4);
  await expect(page.locator('.usermenu .um-first')).toHaveText('alice');

  // The cookie path /syslog: the cookie is only sent to URLs below it.
  const session = (await context.cookies(`${app}/`)).find(
    (c) => c.name === 'phylax_viewer_session',
  );
  expect(session?.path).toBe('/syslog');
  expect(problems).toEqual([]);
  expect(outside).toEqual([]);
});

test('navigation, filters, detail and assets below /syslog', async ({ page }) => {
  const problems = watchConsole(page);
  const outside = watchOutside(page);
  await page.goto(`${app}/`);
  await signIn(page);
  await expect(page).toHaveURL(`${app}/`);
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();

  // Stylesheet and fonts come through the proxy.
  const fonts = await page.evaluate(async () => {
    await document.fonts.ready;
    return [...document.fonts].filter((f) => f.status === 'loaded').map((f) => f.family);
  });
  expect(fonts.join()).toContain('Geist');

  // Boosted navigation keeps the prefix.
  await nav(page, 'Messages').click();
  await expect(page).toHaveURL(`${app}/messages`);
  await page.getByLabel('Search').fill('panic');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page).toHaveURL(new RegExp(`^${app}/messages\\?.*q=panic`));
  await expect(page.locator('.message-table tbody tr')).toHaveCount(1);

  await page.locator('.message-table tbody tr').first().locator('.col-time a').click();
  await expect(page).toHaveURL(new RegExp(`^${app}/messages/\\d+\\?.*q=panic`));
  await expect(page.locator('.message-full')).toHaveText('Kernel panic - not syncing');
  await expect(page.locator('[data-copy-url]')).toHaveAttribute(
    'data-copy-url',
    new RegExp(`^/syslog/messages/\\d+$`),
  );

  await nav(page, 'Hosts').click();
  await expect(page).toHaveURL(`${app}/hosts`);
  await page.getByRole('link', { name: 'kitchen-display' }).click();
  await expect(page).toHaveURL(`${app}/messages?host=kitchen-display&range=15m`);
  await expect(page.getByLabel('Time range')).toHaveValue('15m');
  await restoreHistory(page, 'back');
  await expect(page).toHaveURL(`${app}/hosts`);
  await expect(page.getByRole('heading', { name: 'Hosts' })).toBeVisible();
  await restoreHistory(page, 'forward');
  await expect(page).toHaveURL(`${app}/messages?host=kitchen-display&range=15m`);
  await expect(page.getByLabel('Time range')).toHaveValue('15m');
  await page.getByLabel('Time range').selectOption('all');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page).toHaveURL(/range=all/);
  await expect(page.locator('.message-table tbody')).toContainText('Grüße aus der Küche');

  await restoreHistory(page, 'back');
  await expect(page).toHaveURL(`${app}/messages?host=kitchen-display&range=15m`);
  await expect(page.getByLabel('Time range')).toHaveValue('15m');
  await restoreHistory(page, 'back');
  await expect(page).toHaveURL(`${app}/hosts`);
  await nav(page, 'Overview').click();
  await expect(page).toHaveURL(`${app}/`);
  expect(problems).toEqual([]);
  expect(outside).toEqual([]);
});

test('live view streams through the proxy', async ({ page, request }) => {
  const problems = watchConsole(page);
  const outside = watchOutside(page);
  await page.goto(`${app}/live`);
  await signIn(page);
  await expect(page).toHaveURL(`${app}/live`);
  await expect(page.locator('[data-live-stream]')).toHaveAttribute(
    'data-live-stream',
    '/syslog/live/stream',
  );
  await expect(page.locator('[data-live-status-text]')).toHaveText('Live');

  await addMessage(request, 'base-path-host', 3, 'E2E below /syslog');
  await expect(page.locator('[data-live-rows] tr').first()).toContainText('E2E below /syslog');
  await expect(page.locator('[data-live-rows] tr').first().locator('.col-time a')).toHaveAttribute(
    'href',
    /^\/syslog\/messages\/\d+$/,
  );

  // Filter form: the stream reconnects with the query below /syslog.
  await page.reload();
  await page.getByLabel('Host').selectOption('base-path-host');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page).toHaveURL(new RegExp(`^${app}/live\\?host=base-path-host&`));
  await expect(page.locator('[data-live-status-text]')).toHaveText('Live');
  await addMessage(request, 'other-host', 3, 'E2E other host is filtered');
  await addMessage(request, 'base-path-host', 3, 'E2E filtered stream');
  await expect(page.locator('[data-live-rows] tr').first()).toContainText('E2E filtered stream');
  await expect(page.locator('[data-live-rows]')).not.toContainText('E2E other host is filtered');
  expect(problems).toEqual([]);
  expect(outside).toEqual([]);
});

test('sign-out returns to the start page below /syslog', async ({ page, request }) => {
  const outside = watchOutside(page);
  await request.delete('http://127.0.0.1:4174/test/logouts');
  await page.goto(`${app}/`);
  await signIn(page);
  await expect(page.locator('.usermenu .um-first')).toHaveText('alice');

  await signOut(page);
  await expect(page).toHaveURL(`${app}/`);
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
  expect(await providerLogouts(request)).toEqual([{ idTokenHint: true }]);

  await page.goto(`${app}/hosts`);
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
  expect(outside).toEqual([]);
});

test('deleting a host below /syslog', async ({ page, request }) => {
  const problems = watchConsole(page);
  const outside = watchOutside(page);
  await clearServiceDeletions(request);
  await page.goto(`${app}/`);
  await signIn(page);
  await nav(page, 'Hosts').click();
  await expect(page).toHaveURL(`${app}/hosts`);
  await expect(page.locator('#delete-host-form')).toHaveAttribute(
    'action',
    '/syslog/api/delete-host',
  );
  await deleteHost(page, 'router', 'Delete messages');
  await expect(page.locator('.toast').last()).toContainText('Deleted the messages of router');
  expect(await serviceDeletions(request)).toEqual([{ host: 'router', removeHost: false }]);
  expect(problems).toEqual([]);
  expect(outside).toEqual([]);
});
