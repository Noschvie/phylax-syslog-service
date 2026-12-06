// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Phase 3b of docs/requirements/responsive-web-gui-v0.5.md: the live view
// recovers without a page reload (R-2 to R-5, R-7). Runs after
// responsive.spec.js; it adds messages.

const { test, expect } = require('@playwright/test');
const { addMessage, signIn, watchConsole } = require('./helpers');

const status = (page) => page.locator('[data-live-status-text]');
const liveRows = (page) => page.locator('[data-live-rows] tr');

async function expectNoDuplicateRows(page) {
  const ids = await liveRows(page).evaluateAll((rows) => rows.map((row) => row.dataset.id));
  expect(ids.length).toBeGreaterThan(0);
  expect(new Set(ids).size).toBe(ids.length);
}

// A stream the server refuses (503) closes the EventSource for good.
async function refuseStream(page) {
  await page.route('**/live/stream**', (route) =>
    route.fulfill({ status: 503, contentType: 'text/plain', body: 'unavailable' }),
  );
}

test('a refused stream shows Disconnected and Reconnect opens it again', async ({
  page,
  request,
}) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  await refuseStream(page);
  await page.goto('/live');
  await expect(status(page)).toHaveText('Disconnected');
  await expect(page.locator('[data-live-status] .status-indicator')).toHaveClass(/fail/);
  const reconnect = page.getByRole('button', { name: 'Reconnect', exact: true });
  await expect(reconnect).toBeVisible();
  // R-8: nothing to pause while the stream is closed.
  await expect(page.locator('[data-live-pause]')).toBeDisabled();

  await page.unroute('**/live/stream**');
  await addMessage(request, 'e2e-recover', 3, 'E2E after reconnect');
  await reconnect.click();
  await expect(status(page)).toHaveText('Live');
  await expect(reconnect).toBeHidden();
  await expect(page.locator('[data-live-pause]')).toBeEnabled();
  await expect(liveRows(page).first()).toContainText('E2E after reconnect');
  await expectNoDuplicateRows(page);
  // the failed stream requests are the only console errors
  expect(problems.filter((p) => !p.includes('503'))).toEqual([]);
});

test('the stream reopens when the tab becomes visible again', async ({ page, request }) => {
  await page.goto('/');
  await signIn(page);
  await refuseStream(page);
  await page.goto('/live');
  await expect(status(page)).toHaveText('Disconnected');

  // The tablet sleeps; messages arrive meanwhile; it wakes up.
  await page.unroute('**/live/stream**');
  await addMessage(request, 'e2e-recover', 4, 'E2E while asleep');
  await page.evaluate(() => document.dispatchEvent(new Event('visibilitychange')));
  await expect(status(page)).toHaveText('Live');
  await expect(liveRows(page).first()).toContainText('E2E while asleep');
  await expectNoDuplicateRows(page);
});

test('leaving the live view and coming back resumes without gaps or duplicates', async ({
  page,
  request,
}) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  await page.goto('/live');
  await expect(status(page)).toHaveText('Live');
  await addMessage(request, 'e2e-recover', 6, 'E2E before leaving');
  await expect(liveRows(page).first()).toContainText('E2E before leaving');

  // A full navigation away and back.
  await page.goto('/hosts');
  await addMessage(request, 'e2e-recover', 6, 'E2E while away');
  await page.goBack();
  await expect(status(page)).toHaveText('Live');
  await expect(liveRows(page).first()).toContainText('E2E while away');
  await expect(liveRows(page).filter({ hasText: 'E2E before leaving' })).toHaveCount(1);
  await expectNoDuplicateRows(page);

  await page.goForward();
  await expect(page.getByRole('heading', { name: 'Hosts' })).toBeVisible();
  await page.goBack();
  await expect(status(page)).toHaveText('Live');
  await addMessage(request, 'e2e-recover', 6, 'E2E after coming back');
  await expect(liveRows(page).first()).toContainText('E2E after coming back');
  await expectNoDuplicateRows(page);
  expect(problems).toEqual([]);
});

// Chromium under test does not keep these pages in the back/forward cache,
// so the cache round trip is replayed with the events the browser sends.
test('a page restored from the back/forward cache resumes after its newest row', async ({
  page,
  request,
}) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  await page.goto('/live');
  await expect(status(page)).toHaveText('Live');
  const before = await liveRows(page).count();

  await page.evaluate(() =>
    window.dispatchEvent(new PageTransitionEvent('pagehide', { persisted: true })),
  );
  await addMessage(request, 'e2e-recover', 6, 'E2E while in the cache');
  await page.waitForTimeout(1500); // the closed stream must not deliver it
  await expect(liveRows(page).filter({ hasText: 'E2E while in the cache' })).toHaveCount(0);

  const streams = [];
  page.on('request', (r) => {
    if (r.url().includes('/live/stream')) streams.push(r.url());
  });
  await page.evaluate(() =>
    window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true })),
  );
  await expect(status(page)).toHaveText('Live');
  await expect(liveRows(page).first()).toContainText('E2E while in the cache');
  await expect(liveRows(page)).toHaveCount(before + 1);
  expect(streams.at(-1)).toMatch(/[?&]after=\d+/);
  await expectNoDuplicateRows(page);
  expect(problems).toEqual([]);
});

test('paused: the counter shows when the cap of 100 rows is reached', async ({ page, request }) => {
  await page.goto('/');
  await signIn(page);
  await page.goto('/live?host=e2e-flood');
  await expect(status(page)).toHaveText('Live');
  await page.getByRole('button', { name: 'Pause' }).click();
  await expect(status(page)).toHaveText('Paused');
  for (let i = 0; i < 101; i++) {
    await addMessage(request, 'e2e-flood', 6, `E2E flood ${i}`);
  }
  await expect(page.locator('[data-live-pending]')).toHaveText('· 100+ new');
  await page.getByRole('button', { name: 'Resume' }).click();
  await expect(status(page)).toHaveText('Live');
  await expect(liveRows(page)).toHaveCount(100);
  await expect(liveRows(page).first()).toContainText('E2E flood 100');
  await expectNoDuplicateRows(page);
});

// F-2: 1,000 messages within 10 s keep the page responsive (no long task over
// 200 ms) and the table never holds more than data-live-max rows.
test('a burst of 1,000 messages in 10 s keeps the live view responsive', async ({
  page,
  request,
}) => {
  test.setTimeout(60_000);
  await page.goto('/');
  await signIn(page);
  await page.goto('/live?host=e2e-burst');
  await expect(status(page)).toHaveText('Live');
  await page.evaluate(() => {
    window.__longTasks = [];
    window.__maxRows = 0;
    new PerformanceObserver((list) => {
      for (const entry of list.getEntries()) window.__longTasks.push(Math.round(entry.duration));
    }).observe({ type: 'longtask' });
    const rows = document.querySelector('[data-live-rows]');
    new MutationObserver(() => {
      window.__maxRows = Math.max(window.__maxRows, rows.rows.length);
    }).observe(rows, { childList: true });
  });
  const response = await request.post('http://127.0.0.1:4174/test/burst', {
    form: { host: 'e2e-burst', count: '1000', seconds: '10' },
  });
  expect(response.status()).toBe(202);
  await expect(liveRows(page).first()).toContainText('E2E burst 999', { timeout: 30_000 });
  const result = await page.evaluate(() => ({
    longTasks: window.__longTasks,
    maxRows: window.__maxRows,
  }));
  console.log(`F-2: long tasks ${JSON.stringify(result.longTasks)}, max rows ${result.maxRows}`);
  expect(Math.max(0, ...result.longTasks)).toBeLessThanOrEqual(200);
  expect(result.maxRows).toBeLessThanOrEqual(100);
  await expect(liveRows(page)).toHaveCount(100);
  await expectNoDuplicateRows(page);
});
