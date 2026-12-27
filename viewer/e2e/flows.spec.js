// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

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
  openUserMenu,
  signOut,
} = require('./helpers');

test('sign-in protects the pages and returns to the requested page', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/messages?host=nas&range=all');
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
  await expect(page.locator('.message-table')).toHaveCount(0);

  await signIn(page, 'alice');
  await expect(page).toHaveURL(/\/messages\?host=nas&range=all$/);
  await expect(page.getByRole('heading', { name: 'Messages' })).toBeVisible();
  await expect(page.locator('.message-table tbody tr')).toHaveCount(4);
  await expect(page.locator('.usermenu .um-first')).toHaveText('alice');
  await expect(page.getByText('No sign-in')).toHaveCount(0);
  expect(problems).toEqual([]);
});

test('hosts discover running deletions with one request and poll only the running host', async ({
  page,
  context,
  request,
}) => {
  await clearServiceDeletions(request);
  await page.goto('/hosts');
  await signIn(page);
  await expect(page.getByRole('button', { name: 'Delete host nas', exact: true })).toBeVisible();
  await page.close();
  const configured = await request.post('http://127.0.0.1:4174/test/deletions', {
    form: { durationMs: '30000' },
  });
  expect(configured.ok()).toBeTruthy();
  const started = await request.delete('http://127.0.0.1:4174/test/service/api/hosts/nas', {
    headers: { Authorization: 'Bearer ' + 'e2e-service-token' },
  });
  expect(started.status()).toBe(202);

  const hostsPage = await context.newPage();
  const problems = watchConsole(hostsPage);
  const discoveries = [];
  const polls = [];
  hostsPage.on('request', (req) => {
    const url = new URL(req.url());
    if (url.pathname === '/api/host-deletions') discoveries.push(url.search);
    if (url.pathname === '/api/host-deletion') polls.push(url.searchParams.get('hostname'));
  });
  await hostsPage.goto('/hosts');
  await expect(
    hostsPage.locator('[data-deletion-state]').filter({ hasText: 'deleting…' }),
  ).toBeVisible();
  await expect.poll(() => polls.length).toBeGreaterThan(0);
  expect(discoveries).toEqual(['?state=running']);
  expect(polls).toEqual(['nas']);
  expect(problems).toEqual([]);
  await hostsPage.close();
  await clearServiceDeletions(request);
});

for (const closeDialog of [false, true]) {
  test(`slow host deletion reports progress${closeDialog ? ' after closing the dialog and reloading' : ' and its result'}`, async ({
    page,
    request,
  }) => {
    const problems = watchConsole(page);
    await clearServiceDeletions(request);
    const configured = await request.post('http://127.0.0.1:4174/test/deletions', {
      form: { durationMs: '6500' },
    });
    expect(configured.ok()).toBeTruthy();
    await page.goto('/hosts');
    await signIn(page);
    await page.getByRole('button', { name: 'Delete host nas', exact: true }).click();
    const dialog = page.getByRole('dialog', { name: 'Delete host' });
    await dialog.getByRole('button', { name: 'Delete', exact: true }).click();
    await expect(dialog.locator('.dialog-progress')).toHaveText('Deleting… 0 messages');
    await expect(dialog.locator('.dialog-progress')).toHaveText(/Deleting… [1-3] messages/);
    if (closeDialog) {
      await dialog.getByRole('button', { name: 'Cancel' }).click();
      await expect(dialog).toBeHidden();
      await expect(
        page.locator('[data-deletion-state]').filter({ hasText: 'deleting…' }),
      ).toBeVisible();
      // A second line in the host cell with the progress, not in the narrow
      // actions column.
      const marker = page
        .locator('.host-table tr', { has: page.getByRole('link', { name: 'nas', exact: true }) })
        .locator('td.col-host [data-deletion-state]');
      await expect(marker).toHaveText(/^deleting… [0-3] messages?$/);
      await page.reload();
      await expect(
        page.locator('[data-deletion-state]').filter({ hasText: 'deleting…' }),
      ).toBeVisible();
      await page.getByRole('button', { name: 'Delete host nas', exact: true }).click();
      await expect(dialog.locator('.dialog-progress')).toHaveText(/Deleting… [1-3] messages/);
      await page.keyboard.press('Escape');
    }

    await expect(dialog).toBeHidden();
    await expect(page.locator('.toast').last()).toHaveText(
      'Removed nas: 4 messages, 2 files, 3 history rows.',
    );
    await expect(page.locator('[data-deletion-state]')).toHaveCount(0);
    expect(await serviceDeletions(request)).toEqual([{ host: 'nas', removeHost: true }]);
    expect(problems).toEqual([]);
    await clearServiceDeletions(request);
  });
}

test('failed host deletion keeps its partial result and refreshes on close', async ({
  page,
  request,
}) => {
  const problems = watchConsole(page);
  await clearServiceDeletions(request);
  const configured = await request.post('http://127.0.0.1:4174/test/deletions', {
    form: { durationMs: '1800', error: 'disk error' },
  });
  expect(configured.ok()).toBeTruthy();
  await page.goto('/hosts');
  await signIn(page);
  await page.getByRole('button', { name: 'Delete host nas', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Delete host' });
  await dialog.getByRole('button', { name: 'Delete', exact: true }).click();
  // The service's error text stays in its log; the dialog shows a fixed text.
  const failed =
    'The deletion stopped before it finished (database or file error, or a service restart); see the service log.';
  await expect(dialog.locator('.dialog-error')).toHaveText(failed);
  await expect(dialog.locator('.dialog-progress')).toHaveText('Deleted 4 messages');
  await expect(page.locator('.toast').last()).toHaveText(
    `Deletion of nas failed after deleting 4 messages, 2 files, 3 history rows: ${failed}`,
  );
  const refreshed = page.waitForResponse((response) => response.url().endsWith('/hosts'));
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await refreshed;
  expect(problems).toEqual([]);
  await clearServiceDeletions(request);
});

test('host deletion started elsewhere is followed instead of failing with 409', async ({
  page,
  request,
}) => {
  const problems = watchConsole(page);
  await clearServiceDeletions(request);
  const configured = await request.post('http://127.0.0.1:4174/test/deletions', {
    form: { durationMs: '3000' },
  });
  expect(configured.ok()).toBeTruthy();
  await page.goto('/hosts');
  await signIn(page);
  await page.getByRole('button', { name: 'Delete host nas', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Delete host' });
  await expect(dialog).toBeVisible();
  // Another tab starts the same deletion while this dialog is open.
  const started = await request.delete('http://127.0.0.1:4174/test/service/api/hosts/nas', {
    headers: { Authorization: 'Bearer e2e-service-token' },
  });
  expect(started.status()).toBe(202);
  await dialog.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(dialog.locator('.dialog-progress')).toHaveText(/Deleting… [0-3] messages/);
  await expect(dialog.locator('.dialog-error')).toBeHidden();
  await expect(dialog).toBeHidden();
  await expect(page.locator('.toast').last()).toHaveText(
    'Removed nas: 4 messages, 2 files, 3 history rows.',
  );
  expect(await serviceDeletions(request)).toEqual([{ host: 'nas', removeHost: true }]);
  // The browser logs the expected 409 of /api/delete-host as a failed resource.
  expect(problems.filter((p) => !p.includes('409 (Conflict)'))).toEqual([]);
  await clearServiceDeletions(request);
});

test('removing a host that keeps sending says that it stays in the list', async ({
  page,
  request,
}) => {
  const problems = watchConsole(page);
  await clearServiceDeletions(request);
  const configured = await request.post('http://127.0.0.1:4174/test/deletions', {
    form: { keepsHost: 'true' },
  });
  expect(configured.ok()).toBeTruthy();
  await page.goto('/hosts');
  await signIn(page);
  await deleteHost(page, 'nas', 'Remove host completely');
  await expect(page.locator('.toast').last()).toHaveText(
    'Removed nas: 4 messages, 2 files, 3 history rows. nas sent new messages meanwhile and stays in the list.',
  );
  expect(problems).toEqual([]);
  await clearServiceDeletions(request);
});

test('navigation, filters and message detail', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
  // 12 of the 14 fixture messages are from the last 24 hours, 3 of them errors.
  await expect(page.locator('.status-card').nth(1)).toContainText('12');
  await expect(page.locator('.status-card').nth(1)).toContainText('3 errors or worse');

  // Sidebar links are boosted by htmx; the page changes without a reload.
  await nav(page, 'Messages').click();
  await expect(page).toHaveURL(/\/messages$/);
  await page.getByLabel('Search').fill('panic');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page).toHaveURL(/q=panic/);
  await expect(page.locator('.message-table tbody tr')).toHaveCount(1);
  await expect(page.locator('.message-table tbody')).toContainText('Kernel panic - not syncing');

  await page.locator('.message-table tbody tr').first().locator('.col-time a').click();
  await expect(page.getByRole('heading', { name: 'router', exact: true })).toBeVisible();
  await expect(page.locator('.message-full')).toHaveText('Kernel panic - not syncing');
  await expect(page.locator('tr.current')).toHaveCount(1);

  await nav(page, 'Hosts').click();
  await expect(page.locator('.host-table tbody tr.host-row')).toHaveCount(6);
  await page.getByRole('link', { name: 'kitchen-display' }).click();
  await expect(page).toHaveURL(/\/messages\?host=kitchen-display&range=15m$/);
  await expect(page.getByLabel('Time range')).toHaveValue('15m');
  await page.getByLabel('Time range').selectOption('all');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page.locator('.message-table tbody')).toContainText('Grüße aus der Küche');
  expect(problems).toEqual([]);
});

test('host and device links start with a bookmarkable 15-minute range', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/messages?host=nas&range=all');
  await signIn(page);
  await nav(page, 'Hosts').click();
  await page.locator('.host-table').getByRole('link', { name: 'nas', exact: true }).click();
  await expect(page).toHaveURL(/\/messages\?host=nas&range=15m$/);
  await expect(page.getByLabel('Host')).toHaveValue('nas');
  await expect(page.getByLabel('Time range')).toHaveValue('15m');
  await expect(page.locator('.message-table tbody tr')).toHaveCount(3);
  await expect(page.locator('.message-table tbody tr[data-id="1"]')).toHaveCount(0);

  await restoreHistory(page, 'back');
  await expect(page).toHaveURL(/\/hosts$/);
  await expect(page.getByRole('heading', { name: 'Hosts' })).toBeVisible();
  await restoreHistory(page, 'forward');
  await expect(page).toHaveURL(/\/messages\?host=nas&range=15m$/);
  await expect(page.getByLabel('Time range')).toHaveValue('15m');

  await page.reload();
  await expect(page.getByLabel('Host')).toHaveValue('nas');
  await expect(page.getByLabel('Time range')).toHaveValue('15m');
  await page.getByLabel('Time range').selectOption('all');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page).toHaveURL(/range=all/);
  await expect(page.locator('.message-table tbody tr')).toHaveCount(4);
  await expect(page.locator('.message-table tbody tr[data-id="1"]')).toHaveCount(1);

  await nav(page, 'Messages').click();
  await expect(page.getByLabel('Time range')).toHaveValue('24h');
  await nav(page, 'Hosts').click();
  await page
    .locator('.host-table')
    .getByRole('link', { name: 'Garden Control', exact: true })
    .click();
  await expect(page).toHaveURL(/\/messages\?host=tasmota-A1B2C3&range=15m$/);
  await expect(page.getByLabel('Host')).toHaveValue('tasmota-A1B2C3');
  await expect(page.getByLabel('Time range')).toHaveValue('15m');
  await restoreHistory(page, 'back');
  await expect(page).toHaveURL(/\/hosts$/);
  await expect(page.getByRole('heading', { name: 'Hosts' })).toBeVisible();
  expect(problems).toEqual([]);
});

test('message detail: whole row, older and newer, JSON and copy', async ({ page, context }) => {
  const problems = watchConsole(page);
  await page.goto('/messages?host=nas&range=all');
  await signIn(page);
  const rows = page.locator('.message-table tbody tr');
  await expect(rows).toHaveCount(4);

  // A click on the message text opens the detail page; the filter goes along.
  await rows.first().locator('.col-message').click();
  await expect(page).toHaveURL(/\/messages\/10\?host=nas&range=all$/);
  await expect(page.locator('.step-scope')).toContainText('within the filtered list');
  await expect(page.locator('.step-nav')).toContainText('Newer ›');
  await expect(page.locator('a[rel="next"]')).toHaveCount(0);

  // ← older, → newer; not while text is selected.
  await page.keyboard.press('ArrowLeft');
  await expect(page).toHaveURL(/\/messages\/9\?host=nas&range=all$/);
  await page.locator('a[rel="prev"]').click();
  await expect(page).toHaveURL(/\/messages\/8\?host=nas&range=all$/);
  // Wait for the boosted swap to settle before selecting, or the selection is lost.
  await expect(page.locator('a[rel="next"]')).toHaveAttribute('href', /\/messages\/9\?/);
  await page.waitForFunction(
    () => !document.querySelector('.htmx-request, .htmx-swapping, .htmx-settling'),
  );
  await page.evaluate(() => {
    const range = document.createRange();
    range.selectNodeContents(document.querySelector('[data-message-raw]'));
    window.getSelection().removeAllRanges();
    window.getSelection().addRange(range);
  });
  await expect.poll(() => page.evaluate(() => window.getSelection().toString())).not.toBe('');
  await page.keyboard.press('ArrowRight');
  await expect(page).toHaveURL(/\/messages\/8\?host=nas&range=all$/);
  await page.evaluate(() => window.getSelection().removeAllRanges());
  await page.keyboard.press('ArrowRight');
  await expect(page).toHaveURL(/\/messages\/9\?host=nas&range=all$/);

  // The host link in a row keeps its own target.
  await page.goto('/messages?range=all&host=tasmota-9FBF00');
  await page.locator('.message-table tbody tr').last().locator('.col-host a').click();
  await expect(page).toHaveURL(/\/messages\?host=tasmota-9FBF00&range=all$/);
  await expect(page.getByLabel('Time range')).toHaveValue('all');

  // Tasmota JSON: formatted by default, the raw text one click away.
  await page.goto('/messages/3');
  await expect(page.locator('.message-prefix')).toHaveText('MQT: tele/tasmota_9FBF00/STATE =');
  await expect(page.locator('.message-json')).toHaveText('{\n  "POWER": "ON"\n}');
  await expect(page.locator('[data-message-raw]')).toBeHidden();
  await page.getByRole('button', { name: 'Raw', exact: true }).click();
  await expect(page.locator('[data-message-raw]')).toBeVisible();
  await expect(page.locator('.message-json')).toBeHidden();
  await expect(page.getByRole('button', { name: 'Raw', exact: true })).toHaveAttribute(
    'aria-pressed',
    'true',
  );

  // Copy text and permalink (127.0.0.1 is a secure context).
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.getByRole('button', { name: 'Copy text' }).click();
  await expect(page.locator('[data-copy-status]')).toHaveText('Text copied');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
    'MQT: tele/tasmota_9FBF00/STATE = {"POWER":"ON"}',
  );
  await page.getByRole('button', { name: 'Copy link' }).click();
  await expect(page.locator('[data-copy-status]')).toHaveText('Link copied');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
    'http://127.0.0.1:4173/messages/3',
  );

  // Similar messages: same host and tag in the last 24 hours.
  await expect(
    page.getByRole('link', { name: /messages with tag tasmota in the last 24 h/ }),
  ).toBeVisible();
  expect(problems).toEqual([]);
});

test('host links in detail and live open recent messages', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/messages/10');
  await signIn(page);
  const fields = page.getByRole('region', { name: 'Fields' });
  await expect(fields.getByRole('link', { name: 'nas' })).toHaveAttribute(
    'href',
    '/messages?host=nas&range=15m',
  );
  await expect(page.getByRole('link', { name: 'All messages of nas' })).toHaveAttribute(
    'href',
    '/messages?host=nas&range=all',
  );
  await fields.getByRole('link', { name: 'nas' }).click();
  await expect(page).toHaveURL(/\/messages\?host=nas&range=15m$/);
  await expect(page.getByLabel('Time range')).toHaveValue('15m');

  await page.goto('/messages/10');
  await page.getByRole('region', { name: 'Context' }).locator('.col-host a').first().click();
  await expect(page).toHaveURL(/\/messages\?host=nas&range=15m$/);
  await expect(page.getByLabel('Time range')).toHaveValue('15m');

  await page.goto('/live');
  await expect(page.locator('[data-live-rows] tr')).toHaveCount(14);
  const link = page.locator('[data-live-rows] .col-host a').first();
  const host = await link.textContent();
  await link.click();
  await expect(page).toHaveURL(
    new RegExp(`/messages\\?host=${encodeURIComponent(host)}&range=15m$`),
  );
  await expect(page.getByLabel('Host')).toHaveValue(host);
  await expect(page.getByLabel('Time range')).toHaveValue('15m');
  expect(problems).toEqual([]);
});

test('status bar and service page', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();

  // The live part of the status bar loads after the page (test double: degraded).
  const bar = page.locator('footer.status-bar');
  const service = bar.getByRole('link', { name: 'Syslog service status: Degraded' });
  await expect(service).toContainText('Degraded · e2e');
  await expect(bar).toContainText(/\d+ messages/);
  await expect(bar).toContainText('times in UTC');

  await service.click();
  await expect(page).toHaveURL(/\/service$/);
  await expect(page.getByRole('heading', { name: 'Service', exact: true })).toBeVisible();
  await expect(page.locator('.check-list li')).toHaveCount(4);
  await expect(page.locator('.check-list')).toContainText('last run failed');

  // MQTT broker with the devices of discovery.json; one row of equal height (#236).
  const mqtt = page.getByRole('article', { name: 'MQTT broker' });
  await expect(mqtt).toContainText('Connected');
  await expect(mqtt).toContainText('2 devices');
  const boxes = () =>
    page.locator('.service-panels > *').evaluateAll((tiles) =>
      tiles.map((tile) => {
        const { x, y, height } = tile.getBoundingClientRect();
        return { x: Math.round(x), y: Math.round(y), height: Math.round(height) };
      }),
    );
  // Same header in all tiles (#238): title, state and details at the same height.
  await expect(page.getByRole('article', { name: 'Health checks' })).toContainText('3 of 4 passed');
  for (const part of ['.tile-title', '.card-value', '.tile-details']) {
    const tops = await page
      .locator(`.service-panels ${part}`)
      .evaluateAll((parts) =>
        parts.map((element) => Math.round(element.getBoundingClientRect().y)),
      );
    expect(tops).toHaveLength(3);
    expect(new Set(tops).size).toBe(1);
  }
  const row = await boxes();
  expect(row).toHaveLength(3);
  expect(new Set(row.map((box) => box.y)).size).toBe(1);
  expect(new Set(row.map((box) => box.height)).size).toBe(1);
  await page.setViewportSize({ width: 820, height: 1180 });
  const stack = await boxes();
  expect(new Set(stack.map((box) => box.x)).size).toBe(1);
  expect(stack[0].y).toBeLessThan(stack[1].y);
  expect(stack[1].y).toBeLessThan(stack[2].y);
  expect(problems).toEqual([]);
});

// Count in the accessible name of a day bar: "Sat 5 Dec 2026: 12 messages, …".
function dayTotal(label) {
  return Number(/: ([\d,]+) messages?,/.exec(label)[1].replace(/,/g, ''));
}

test('messages per day: next to the 24 h chart, a bar opens the day', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  const hourly = page.locator('section', {
    has: page.getByRole('heading', { name: 'Messages per hour' }),
  });
  const daily = page.locator('.daily-panel');
  await expect(daily.getByRole('heading', { name: 'Messages per day' })).toBeVisible();
  await expect(daily.locator('.day-bar')).toHaveCount(31);

  // Desktop: side by side.
  const hourlyBox = await hourly.boundingBox();
  const dailyBox = await daily.boundingBox();
  expect(Math.abs(dailyBox.y - hourlyBox.y)).toBeLessThan(2);
  expect(dailyBox.x).toBeGreaterThanOrEqual(hourlyBox.x + hourlyBox.width);

  // The last bar is today; the fixture history starts yesterday, so older
  // days are "no data" and not links.
  const today = daily.locator('.day-bar').last();
  await expect(today).toHaveAttribute('href', /\/messages\?range=\d{4}-\d{2}-\d{2}$/);
  await expect(daily.locator('g.day-bar').first()).toHaveAttribute('aria-label', /no data/);
  const label = await today.getAttribute('aria-label');
  expect(label).toMatch(/\(today so far\)$/);
  const day = await today.getAttribute('data-day');
  const total = dayTotal(label);
  expect(total).toBeGreaterThan(0);

  // The table below the chart is closed by default and stays open once opened.
  const table = daily.locator('details.daily-table');
  await expect(table).not.toHaveAttribute('open');
  await table.locator('summary').click();
  await expect(table).toHaveAttribute('open');
  await expect(table.locator('tbody tr')).toHaveCount(31);
  await expect(table.locator('tbody tr').first()).toBeVisible();
  // The toggle event that stores the state is dispatched asynchronously; wait
  // for it before reloading, or the reload can discard it.
  await expect
    .poll(() =>
      page.evaluate(() => localStorage.getItem('phylax-syslog-open-overview-daily-table')),
    )
    .toBe('open');
  await page.reload();
  await expect(page.locator('.daily-panel details.daily-table')).toHaveAttribute('open');

  // A click on a bar opens the messages of that day, as many as the bar counts.
  await page.locator('.daily-panel .day-bar').last().click();
  await expect(page).toHaveURL(new RegExp(`/messages\\?range=${day}$`));
  await expect(page.getByRole('heading', { name: 'Messages' })).toBeVisible();
  await expect(page.locator('.message-table tbody tr')).toHaveCount(total);
  await expect(page.getByLabel('Time range')).toHaveValue(day);
  expect(problems).toEqual([]);
});

test('overview links open their page: most active host and 24 h count', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  const hosts = page.locator('.hosts-panel .host-list a');
  await expect(hosts.first()).toBeVisible();

  // The links are boosted by htmx and lie inside #overview-content, whose
  // refresh attributes (hx-select, hx-swap) they must not inherit: otherwise
  // the boosted request selects #overview-content from the messages page,
  // finds nothing and leaves an empty page.
  const host = await hosts.first().getAttribute('title');
  await expect(hosts.first()).toHaveAttribute(
    'href',
    `/messages?host=${encodeURIComponent(host)}&range=15m`,
  );
  await hosts.first().click();
  await expect(page).toHaveURL(
    new RegExp(`/messages\\?host=${encodeURIComponent(host)}&range=15m$`),
  );
  await expect(page.getByRole('heading', { name: 'Messages' })).toBeVisible();
  await expect(page.getByLabel('Host')).toHaveValue(host);
  await expect(page.getByLabel('Time range')).toHaveValue('15m');
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(page.locator('.message-table tbody tr').first()).toBeVisible();

  await page.goBack();
  await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
  await page.locator('.status-card').nth(1).locator('.card-value a').click();
  await expect(page).toHaveURL(/\/messages\?range=24h$/);
  await expect(page.locator('.message-table tbody tr')).toHaveCount(12);
  expect(problems).toEqual([]);
});

test('messages per day on iPad portrait: below the 24 h chart', async ({ page }) => {
  const problems = watchConsole(page);
  await page.setViewportSize({ width: 768, height: 1024 });
  await page.goto('/');
  await signIn(page);
  const hourly = page.locator('section', {
    has: page.getByRole('heading', { name: 'Messages per hour' }),
  });
  const daily = page.locator('.daily-panel');
  await expect(daily.locator('.daily-chart')).toBeVisible();
  const hourlyBox = await hourly.boundingBox();
  const dailyBox = await daily.boundingBox();
  expect(dailyBox.y).toBeGreaterThanOrEqual(hourlyBox.y + hourlyBox.height);
  expect(Math.abs(dailyBox.width - hourlyBox.width)).toBeLessThan(2);

  const today = daily.locator('a.day-bar').last();
  const total = dayTotal(await today.getAttribute('aria-label'));
  await today.click();
  await expect(page).toHaveURL(/\/messages\?range=\d{4}-\d{2}-\d{2}$/);
  await expect(page.locator('.message-table tbody tr')).toHaveCount(total);
  expect(problems).toEqual([]);
});

test('live view shows new messages and pauses', async ({ page, request }) => {
  const problems = watchConsole(page);
  await page.goto('/live');
  await signIn(page);
  await expect(page.locator('[data-live-status-text]')).toHaveText('Live');
  await expect(page.locator('[data-live-rows] tr')).toHaveCount(14);

  await expect(page.locator('[data-live-empty]')).toBeHidden();
  await addMessage(request, 'e2e-host', 3, 'E2E live message');
  await expect(page.locator('[data-live-rows] tr').first()).toContainText('E2E live message');

  // R-8: the pause control and the count of held messages stand next to the
  // state; the right-hand count stays the rows in the table.
  const pause = page.locator('[data-live-pause]');
  const count = page.locator('[data-live-count]');
  const pending = page.locator('[data-live-pending]');
  await expect(count).toHaveText('15 messages');
  await expect(pending).toBeHidden();
  await page.getByRole('button', { name: 'Pause' }).click();
  await expect(pause).toHaveAttribute('aria-pressed', 'true');
  await expect(pause).toHaveAccessibleName('Resume');
  await expect(page.locator('[data-live-status-text]')).toHaveText('Paused');
  await addMessage(request, 'e2e-host', 3, 'E2E while paused');
  await expect(pending).toHaveText('· 1 new');
  await expect(count).toHaveText('15 messages');
  await expect(page.locator('[data-live-rows]')).not.toContainText('E2E while paused');
  await page.getByRole('button', { name: 'Resume' }).click();
  await expect(pause).toHaveAttribute('aria-pressed', 'false');
  await expect(pending).toBeHidden();
  await expect(page.locator('[data-live-rows] tr').first()).toContainText('E2E while paused');
  await expect(count).toHaveText('16 messages');

  // Filter: only errors and worse of e2e-host (new host: reload the list).
  await page.reload();
  await page.getByLabel('Host').selectOption('e2e-host');
  await page.getByLabel('Severity').selectOption('3');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page.locator('[data-live-rows] tr')).toHaveCount(2);
  await addMessage(request, 'e2e-host', 6, 'E2E info is filtered');
  await addMessage(request, 'e2e-host', 2, 'E2E critical passes');
  await expect(page.locator('[data-live-rows] tr').first()).toContainText('E2E critical passes');
  await expect(page.locator('[data-live-rows]')).not.toContainText('E2E info is filtered');
  expect(problems).toEqual([]);
});

test('a user without the client role is denied and can sign out', async ({ page }) => {
  await page.goto('/');
  await signIn(page, 'bob');
  await expect(page.getByRole('heading', { name: 'Access denied' })).toBeVisible();
  await expect(page.getByText('syslog-viewer', { exact: true })).toBeVisible();
  await expect(page.locator('.message-table')).toHaveCount(0);
  await page.goto('/messages');
  await expect(page.getByRole('heading', { name: 'Access denied' })).toBeVisible();

  await page.getByLabel('Access denied').getByRole('button', { name: 'Sign out' }).click();
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
});

test('sign-out ends the Keycloak session too', async ({ page, request }) => {
  await request.delete('http://127.0.0.1:4174/test/logouts');
  await page.goto('/');
  await signIn(page);
  await expect(page.locator('.usermenu .um-first')).toHaveText('alice');

  await signOut(page);
  await expect(page).toHaveURL('http://127.0.0.1:4173/');
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
  expect(await providerLogouts(request)).toEqual([{ idTokenHint: true }]);

  // The old session cookie no longer opens pages.
  await page.goto('/hosts');
  await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
});

test('theme: Light, Dark and Auto in the user menu, kept across pages', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  const html = page.locator('html');
  // Without a stored choice the theme follows the system (Auto).
  await expect(html).toHaveAttribute('data-theme', 'light');
  let menu = await openUserMenu(page);
  await expect(menu.getByRole('button', { name: 'Auto' })).toHaveAttribute('aria-pressed', 'true');
  await expect(menu.getByText('Auto follows your system')).toBeVisible();

  await menu.getByRole('button', { name: 'Dark' }).click();
  await expect(html).toHaveAttribute('data-theme', 'dark');
  await expect(menu.getByRole('button', { name: 'Dark' })).toHaveAttribute('aria-pressed', 'true');
  await expect(menu.getByText('Auto follows your system')).toBeHidden();

  // Boosted navigation and a full load keep the choice.
  await nav(page, 'Hosts').click();
  await expect(page.getByRole('heading', { name: 'Hosts' })).toBeVisible();
  await expect(html).toHaveAttribute('data-theme', 'dark');
  await page.goto('/live');
  await expect(html).toHaveAttribute('data-theme', 'dark');
  menu = await openUserMenu(page);
  await expect(menu.getByRole('button', { name: 'Dark' })).toHaveAttribute('aria-pressed', 'true');

  // Auto removes the choice and follows the system, also when it changes.
  await menu.getByRole('button', { name: 'Auto' }).click();
  expect(await page.evaluate(() => localStorage.getItem('phylax-syslog-theme'))).toBeNull();
  await expect(html).toHaveAttribute('data-theme', 'light');
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(html).toHaveAttribute('data-theme', 'dark');
  expect(problems).toEqual([]);
});

test('shell: top bar, user menu, skip link and crumbs', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  await expect(page.locator('aside')).toHaveCount(0);
  for (const name of ['Overview', 'Messages', 'Live', 'Hosts', 'Service']) {
    await expect(nav(page, name)).toBeVisible();
  }
  await expect(nav(page, 'Overview')).toHaveAttribute('aria-current', 'page');
  await expect(page.locator('.crumbs')).toHaveCount(0);

  // The menu opens by keyboard and closes on Escape and on a click outside.
  const menu = page.locator('details.usermenu');
  await menu.locator('summary').focus();
  await page.keyboard.press('Enter');
  await expect(menu.getByText('syslog-viewer')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(menu.getByText('syslog-viewer')).toBeHidden();
  await expect(menu.locator('summary')).toBeFocused();
  await menu.locator('summary').click();
  await page.getByRole('heading', { name: 'Overview' }).click();
  await expect(menu.getByText('syslog-viewer')).toBeHidden();

  // The skip link is the first Tab stop and moves the focus to the page.
  await page.goto('/messages?host=nas&range=all');
  await page.keyboard.press('Tab');
  await expect(page.getByRole('link', { name: 'Skip to content' })).toBeFocused();
  await page.keyboard.press('Enter');
  await expect(page.locator('main#main')).toBeFocused();

  // A message lies below Messages; its crumb leads back to the filtered list.
  await page.locator('.message-table tbody tr').first().locator('.col-time a').click();
  const crumbs = page.getByRole('navigation', { name: 'Breadcrumb' });
  await expect(crumbs).toContainText('Messages');
  await expect(nav(page, 'Messages')).toHaveAttribute('aria-current', 'page');
  await crumbs.getByRole('link', { name: 'Messages' }).click();
  await expect(page).toHaveURL(/\/messages\?host=nas&range=all$/);
  expect(problems).toEqual([]);
});

for (const viewport of [
  { width: 1920, height: 1080 },
  { width: 1180, height: 820 },
  { width: 820, height: 1180 },
  { width: 720, height: 900 },
  { width: 375, height: 812 },
]) {
  test(`shell at ${viewport.width} px: one-line top bar, no horizontal page scroll`, async ({
    page,
  }) => {
    await page.setViewportSize(viewport);
    await page.goto('/');
    await signIn(page);
    for (const path of ['/', '/messages', '/live', '/hosts', '/service']) {
      await page.goto(path);
      const layout = await page.evaluate(() => ({
        scroll: document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth,
        brand: document.querySelector('.tb-brand').getBoundingClientRect(),
        menu: document.querySelector('.usermenu').getBoundingClientRect(),
      }));
      expect(layout.scroll, `${path}: horizontal page scroll`).toBeLessThanOrEqual(0);
      if (viewport.width < 720) {
        // phone header instead of the top bar (S-6a)
        await expect(page.locator('.ph')).toBeVisible();
        await expect(page.locator('.tb')).toBeHidden();
        continue;
      }
      await expect(page.locator('.ph')).toBeHidden();
      // brand and user menu share the first line of the header
      expect(
        Math.abs(
          layout.brand.top + layout.brand.height / 2 - (layout.menu.top + layout.menu.height / 2),
        ),
      ).toBeLessThan(4);
      const groups = await page.locator('.tb-groups').boundingBox();
      expect(groups.height, `${path}: navigation wraps`).toBeLessThanOrEqual(44);
      expect(
        Math.abs(groups.y + groups.height / 2 - (layout.brand.top + layout.brand.height / 2)),
      ).toBeLessThan(4);
    }
  });
}

test('hosts: sort the list by clicking a column header', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  // Boosted navigation (hx-boost): the sort handler must work on a swapped-in page.
  await nav(page, 'Hosts').click();
  await expect(page.getByRole('heading', { name: 'Hosts' })).toBeVisible();

  const table = page.locator('.host-table');
  const header = (name) => table.locator('thead th').filter({ hasText: name });
  const column = (name) =>
    header(name).evaluate((th) =>
      // one tbody per host (#183): the host rows, not the tag rows
      Array.from(th.closest('table').querySelectorAll('tbody > tr.host-row'), (row) => {
        const cell = row.cells[th.cellIndex];
        return cell.dataset.sort ?? cell.textContent.trim();
      }),
    );
  const sorted = (values, numeric, descending) => {
    const order = [...values].sort((a, b) =>
      numeric
        ? Number(a) - Number(b)
        : a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' }),
    );
    return descending ? order.reverse() : order;
  };

  // The server order is marked: last seen, newest first.
  await expect(header('LAST SEEN')).toHaveAttribute('aria-sort', 'descending');
  const lastSeen = await column('LAST SEEN');
  expect(lastSeen).toEqual(sorted(lastSeen, true, true));

  // Counts start with the largest, a second click reverses.
  await header('MESSAGES').getByRole('button').click();
  await expect(header('MESSAGES')).toHaveAttribute('aria-sort', 'descending');
  await expect(header('LAST SEEN')).not.toHaveAttribute('aria-sort');
  const messages = await column('MESSAGES');
  expect(messages).toEqual(sorted(messages, true, true));
  await header('MESSAGES').getByRole('button').click();
  await expect(header('MESSAGES')).toHaveAttribute('aria-sort', 'ascending');
  expect(await column('MESSAGES')).toEqual(sorted(messages, true, false));

  // Text columns start ascending.
  await header('HOST').getByRole('button').click();
  await expect(header('HOST')).toHaveAttribute('aria-sort', 'ascending');
  const hosts = await column('HOST');
  expect(hosts).toEqual(sorted(hosts, false, false));
  await header('HOST').getByRole('button').click();
  expect(await column('HOST')).toEqual(sorted(hosts, false, true));

  // Reloading restores the server order.
  await page.reload();
  await expect(header('LAST SEEN')).toHaveAttribute('aria-sort', 'descending');
  await expect(header('HOST')).not.toHaveAttribute('aria-sort');
  expect(problems).toEqual([]);
});

// M-7 (v0.6, #144): with device names (MQTT discovery) the device name is a second way into
// a host. It sorts by its text, hosts without a name stay last, and it stays
// visible on the iPad in portrait.
test('hosts: the device name opens the messages of its host', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  await nav(page, 'Hosts').click();
  await expect(page.getByRole('heading', { name: 'Hosts' })).toBeVisible();

  const table = page.locator('.host-table');
  const header = table.locator('thead th').filter({ hasText: 'DEVICE NAME' });
  await header.getByRole('button').click();
  await expect(header).toHaveAttribute('aria-sort', 'ascending');
  const names = await header.evaluate((th) =>
    Array.from(th.closest('table').querySelectorAll('tbody > tr.host-row'), (row) =>
      row.cells[th.cellIndex].textContent.trim(),
    ),
  );
  expect(names.slice(0, 2)).toEqual(['Garden Control', 'Old Display']);
  expect(names.slice(2).every((name) => name === '–')).toBe(true);
  await expect(table.locator('td.col-device', { hasText: '–' }).locator('a')).toHaveCount(0);

  const link = table.getByRole('link', { name: 'Garden Control' });
  await expect(link).toHaveAttribute(
    'href',
    await table.getByRole('link', { name: 'tasmota-A1B2C3', exact: true }).getAttribute('href'),
  );
  await link.click();
  await expect(page).toHaveURL(/\/messages\?host=tasmota-A1B2C3&range=15m$/);
  await expect(page.getByRole('heading', { name: 'Messages' })).toBeVisible();
  await expect(page.getByLabel('Host')).toHaveValue('tasmota-A1B2C3');
  await expect(page.getByLabel('Time range')).toHaveValue('15m');
  await page.getByLabel('Time range').selectOption('all');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page).toHaveURL(/range=all/);
  const rows = page.locator('.message-table tbody tr');
  await expect(rows.first()).toBeVisible();
  for (const host of await rows.locator('.col-host').allTextContents()) {
    expect(host.trim()).toBe('tasmota-A1B2C3');
  }

  await page.setViewportSize({ width: 820, height: 1180 });
  await page.goto('/hosts');
  await expect(
    page.locator('.host-table').getByRole('link', { name: 'Garden Control' }),
  ).toBeVisible();
  await expect(page.locator('.host-table thead th.col-sender')).toBeHidden();
  expect(problems).toEqual([]);
});

test('hosts: delete a host after navigating there through the top bar', async ({
  page,
  request,
}) => {
  const problems = watchConsole(page);
  await clearServiceDeletions(request);
  await page.goto('/');
  await signIn(page);
  // Boosted navigation (hx-boost): the page is swapped in, not loaded.
  await nav(page, 'Hosts').click();
  await expect(page).toHaveURL('http://127.0.0.1:4173/hosts');
  await expect(page.getByRole('heading', { name: 'Hosts' })).toBeVisible();

  // Cancel closes the dialog without a request.
  await page.getByRole('button', { name: 'Delete host nas' }).click();
  const dialog = page.getByRole('dialog', { name: 'Delete host' });
  await expect(dialog).toBeVisible();
  await expect(dialog.locator('[data-field="messageCount"]')).not.toBeEmpty();
  await expect(dialog.locator('[data-field="lastSeen"]')).not.toBeEmpty();
  await expect(dialog.getByRole('radio', { name: 'Remove host completely' })).toBeChecked();
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused();
  await dialog.getByRole('button', { name: 'Cancel' }).click();
  await expect(dialog).toBeHidden();

  await deleteHost(page, 'nas', 'Delete messages');
  await expect(page.locator('.toast').last()).toHaveText(
    'Deleted the messages of nas: 4 messages, 2 files.',
  );
  // The list is swapped in again; the buttons still work.
  await deleteHost(page, 'nas', 'Remove host completely');
  await expect(page.locator('.toast').last()).toHaveText(
    'Removed nas: 4 messages, 2 files, 3 history rows.',
  );
  expect(await serviceDeletions(request)).toEqual([
    { host: 'nas', removeHost: false },
    { host: 'nas', removeHost: true },
  ]);
  expect(problems).toEqual([]);
});
