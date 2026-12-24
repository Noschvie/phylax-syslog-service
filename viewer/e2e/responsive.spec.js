// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Phase 3d of docs/requirements/responsive-web-gui-v0.5.md: tables on narrow
// screens (M-4, M-4a, M-7), inline expansion in the live view (M-5),
// touch targets (T-1), theme before the first paint (A-2) and contrast (A-3,
// with wcag-contrast.spec.js);
// v0.6: sign-in and access denied centred (S-12).
// Runs after flows.spec.js (the expansion test adds messages).

const { test, expect } = require('@playwright/test');
const { default: AxeBuilder } = require('@axe-core/playwright');
const { addMessage, openUserMenu, signIn, watchConsole } = require('./helpers');

const pages = ['/', '/messages', '/live', '/hosts', '/service', '/messages/10'];

test('overview panels keep their columns and natural host height', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/');
  await signIn(page);
  const hourly = page.locator('.overview-panels > .panel').first();
  const daily = page.locator('.daily-panel');
  const hosts = page.locator('.hosts-panel');
  const table = daily.locator('.daily-table');

  for (const viewport of [
    { width: 820, height: 1180, columns: 1 },
    { width: 900, height: 1024, columns: 1 },
    { width: 901, height: 1024, columns: 2 },
    { width: 1024, height: 768, columns: 2 },
    { width: 1366, height: 1024, columns: 2 },
    { width: 1599, height: 900, columns: 2 },
    { width: 1600, height: 900, columns: 3 },
    { width: 1920, height: 1080, columns: 3 },
  ]) {
    await page.setViewportSize({ width: viewport.width, height: viewport.height });
    const closedHosts = await hosts.boundingBox();
    await table.locator('summary').click();
    await expect(table).toHaveAttribute('open');

    const [hourlyBox, dailyBox, hostsBox] = await Promise.all(
      [hourly, daily, hosts].map((panel) => panel.boundingBox()),
    );
    expect(Math.abs(hostsBox.height - closedHosts.height)).toBeLessThan(2);
    if (viewport.columns === 1) {
      expect(Math.abs(hourlyBox.x - dailyBox.x)).toBeLessThan(2);
      expect(Math.abs(hourlyBox.x - hostsBox.x)).toBeLessThan(2);
      expect(dailyBox.y).toBeGreaterThan(hourlyBox.y + hourlyBox.height);
      expect(hostsBox.y).toBeGreaterThan(dailyBox.y + dailyBox.height);
      expect(Math.abs(hostsBox.width - hourlyBox.width)).toBeLessThan(2);
    } else {
      expect(Math.abs(hourlyBox.y - dailyBox.y)).toBeLessThan(2);
      expect(dailyBox.x).toBeGreaterThanOrEqual(hourlyBox.x + hourlyBox.width);
      if (viewport.columns === 2) {
        expect(Math.abs(hostsBox.x - hourlyBox.x)).toBeLessThan(2);
        expect(Math.abs(hostsBox.width - hourlyBox.width)).toBeLessThan(2);
        expect(hostsBox.y).toBeGreaterThan(dailyBox.y + dailyBox.height);
      } else {
        expect(Math.abs(hostsBox.y - hourlyBox.y)).toBeLessThan(2);
        expect(hostsBox.x).toBeGreaterThanOrEqual(dailyBox.x + dailyBox.width);
        expect(Math.abs(hostsBox.width / hourlyBox.width - 2 / 3)).toBeLessThan(0.01);
      }
    }
    await table.locator('summary').click();
    await expect(table).not.toHaveAttribute('open');
  }
  expect(problems).toEqual([]);
});

test('message table: secondary line on the iPad in portrait, columns on wider screens', async ({
  page,
}) => {
  await page.goto('/messages');
  await signIn(page);
  const row = page.locator('.message-table tbody tr').first();

  await page.setViewportSize({ width: 1180, height: 820 });
  await expect(row.locator('td.col-facility')).toBeVisible();
  await expect(row.locator('.msg-meta')).toBeHidden();
  await expect(row.locator('.t-date')).toBeVisible();

  await page.setViewportSize({ width: 820, height: 1180 });
  await expect(row.locator('td.col-facility')).toBeHidden();
  await expect(row.locator('td.col-tag')).toBeHidden();
  await expect(row.locator('.msg-meta')).toBeVisible();
  await expect(row.locator('.msg-meta')).toHaveText(/^\w+( · .+)?$/);
  await expect(row.locator('.t-date')).toBeVisible();

  // Hosts (M-7): the sender column gives way on the iPad in portrait.
  await page.goto('/hosts');
  await expect(page.locator('.host-table th.col-sender')).toBeHidden();
  await page.setViewportSize({ width: 1180, height: 820 });
  await expect(page.locator('.host-table th.col-sender')).toBeVisible();
});

test('message table: one stacked block per message on a phone', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/messages');
  await signIn(page);
  const row = page.locator('.message-table tbody tr').first();
  await expect(page.locator('.message-table thead')).toHaveCSS('position', 'absolute');
  await expect(row.locator('.t-date')).toBeHidden();
  await expect(row.locator('.msg-meta')).toBeVisible();
  const [time, host, severity, message] = await Promise.all(
    ['.col-time', '.col-host', '.col-severity', '.col-message'].map((cell) =>
      row.locator(cell).boundingBox(),
    ),
  );
  // time, host and severity on the first line, the message below
  expect(Math.abs(time.y - host.y)).toBeLessThan(6);
  expect(Math.abs(time.y + time.height / 2 - (severity.y + severity.height / 2))).toBeLessThan(6);
  expect(message.y).toBeGreaterThan(time.y + time.height - 1);
  const scroll = await page.evaluate(
    () => document.scrollingElement.scrollWidth - document.scrollingElement.clientWidth,
  );
  expect(scroll).toBeLessThanOrEqual(0);
});

test('message detail: the time in the heading stays on one line on a phone', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 });
  await page.goto('/messages/10');
  await signIn(page);
  await page.goto('/messages/10');
  const subtitle = page.locator('.page-heading .subtitle');
  await expect(subtitle).toHaveText(/^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\.\d{3} \S+$/);
  await page.evaluate(() => document.fonts.ready);
  // Narrow and wide digits, short and long time zone abbreviations (#225)
  const sizes = await subtitle.evaluate((element) =>
    [
      '2026-11-11 11:11:11.111 UTC',
      '2026-12-24 20:48:58.888 UTC',
      '2026-12-10 08:44:40.640 CEST',
      '2026-12-10 08:44:40.640 +0545',
    ].map((text) => {
      element.textContent = text;
      const range = document.createRange();
      range.selectNodeContents(element);
      return { lines: range.getClientRects().length, page: document.body.scrollHeight };
    }),
  );
  expect(sizes.map((size) => size.lines)).toEqual([1, 1, 1, 1]);
  expect(new Set(sizes.map((size) => size.page)).size).toBe(1);
});

test('live view: a tap on the message shows the whole text and stays open', async ({
  page,
  request,
}) => {
  const problems = watchConsole(page);
  await page.setViewportSize({ width: 820, height: 1180 });
  await page.goto('/live');
  await signIn(page);
  await expect(page.locator('[data-live-status-text]')).toHaveText('Live');
  await addMessage(request, 'e2e-expand', 3, 'E2E first line\nE2E second line');
  const row = page.locator('[data-live-rows] tr', { hasText: 'E2E first line' });
  const toggle = row.locator('button.msg-toggle');
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(row.locator('.msg-detail')).toBeHidden();

  const leftBefore = await row.evaluate((tr) => tr.closest('.table-scroll').scrollLeft);
  // tapped near its start, where a person sees it
  await page.mouse.click(
    ...(await toggle.boundingBox().then((box) => [box.x + 12, box.y + box.height / 2])),
  );
  await expect(page).toHaveURL(/\/live/); // the tap does not open the detail page
  // the table does not jump sideways to the focused button
  expect(await row.evaluate((tr) => tr.closest('.table-scroll').scrollLeft)).toBe(leftBefore);
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect(row.locator('.message-whole')).toBeVisible();
  await expect(row.locator('.message-whole')).toHaveText('E2E first line\nE2E second line');
  await expect(row.getByRole('link', { name: 'Open details ›' })).toBeVisible();

  // New rows above it leave it open.
  await addMessage(request, 'e2e-expand', 6, 'E2E arrives above');
  await expect(page.locator('[data-live-rows] tr').first()).toContainText('E2E arrives above');
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');

  // Keyboard: Enter folds it, Space opens it again.
  await toggle.focus();
  await page.keyboard.press('Enter');
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(row.locator('.message-whole')).toBeHidden();
  await page.keyboard.press('Space');
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');

  await row.getByRole('link', { name: 'Open details ›' }).click();
  await expect(page.getByRole('navigation', { name: 'Breadcrumb' })).toBeVisible();
  expect(problems).toEqual([]);
});

// T-1: below 75rem every control is at least 44 x 44 px. Links in running
// text (sentences, field lists) are exempt as in WCAG 2.5.8; a hit area
// widened by ::before counts.
for (const viewport of [
  { width: 820, height: 1180 },
  { width: 1180, height: 820 },
  { width: 375, height: 812 },
]) {
  test(`touch targets of at least 44 px at ${viewport.width} px`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await page.goto('/');
    await signIn(page);
    const problems = [];
    for (const path of pages) {
      await page.goto(path);
      await page.waitForTimeout(400);
      const small = await page.evaluate(() => {
        const inline = 'p a, li a, dd a, .host-list a, .stat-sub a, .day-table a';
        const px = (value) => (value.endsWith('px') ? parseFloat(value) : 0);
        const found = [];
        const controls = document.querySelectorAll(
          'a[href], button, summary, input:not([type="hidden"]), select',
        );
        for (const el of controls) {
          if (el.closest(inline) === el || el.closest('.skip, svg, .chart')) continue;
          const rect = el.getBoundingClientRect();
          if (rect.width === 0 || rect.height === 0) continue;
          const style = getComputedStyle(el);
          if (style.visibility === 'hidden') continue;
          const before = getComputedStyle(el, '::before');
          let { width, height } = rect;
          if (before.content !== 'none' && before.position === 'absolute') {
            height += Math.max(0, -px(before.top)) + Math.max(0, -px(before.bottom));
            width += Math.max(0, -px(before.left)) + Math.max(0, -px(before.right));
          }
          if (width < 43.5 || height < 43.5) {
            found.push(
              `${el.tagName.toLowerCase()}.${[...el.classList].join('.')} "${el.textContent.trim().slice(0, 30)}" ${Math.round(width)}x${Math.round(height)}`,
            );
          }
        }
        return [...new Set(found)];
      });
      if (small.length) problems.push(`${path}: ${small.join(' | ')}`);
    }
    expect(problems).toEqual([]);
  });
}

// S-12: heading and card of the sign-in and access denied pages form one
// block in the middle of the space under the header (and above the status
// bar, where a page has one); a block
// taller than that space starts at the top and the page scrolls.
async function authBlockPlacement(page) {
  return page.evaluate(() => {
    const block = document.querySelector('.auth-center');
    const first = block.firstElementChild.getBoundingClientRect();
    const last = block.lastElementChild.getBoundingClientRect();
    const main = document.querySelector('main').getBoundingClientRect();
    const top = document.querySelector('header.top').getBoundingClientRect().bottom;
    const bar = document.querySelector('.status-bar');
    const bottom = bar ? bar.getBoundingClientRect().top : window.innerHeight;
    return {
      dx: Math.abs((first.left + first.right) / 2 - (main.left + main.right) / 2),
      dy: Math.abs((first.top + last.bottom) / 2 - (top + bottom) / 2),
      fits: last.bottom - first.top <= bottom - top - 36,
      gap: first.top - top,
      sides: first.left >= main.left && first.right <= main.right,
    };
  });
}

for (const viewport of [
  { width: 1920, height: 1080 },
  { width: 1180, height: 820 },
  { width: 820, height: 1180 },
  { width: 375, height: 812 },
]) {
  test(`sign-in and access denied are centred at ${viewport.width} px`, async ({ page }) => {
    const problems = watchConsole(page);
    await page.setViewportSize(viewport);
    await page.goto('/');
    await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
    let place = await authBlockPlacement(page);
    expect(place.dx).toBeLessThan(2);
    expect(place.sides).toBe(true);
    if (place.fits) expect(place.dy).toBeLessThan(8);
    else expect(place.gap).toBeGreaterThanOrEqual(0);

    await signIn(page, 'bob');
    await expect(page.getByRole('heading', { name: 'Access denied' })).toBeVisible();
    place = await authBlockPlacement(page);
    expect(place.dx).toBeLessThan(2);
    expect(place.sides).toBe(true);
    if (place.fits) expect(place.dy).toBeLessThan(8);
    else expect(place.gap).toBeGreaterThanOrEqual(0);
    expect(problems).toEqual([]);
  });
}

// R-8 (v0.6, #145): pause control, state and held count on the left, the
// row count on the right; one line at 820 px and wider, at 375 px the bar
// wraps without leaving the panel.
for (const viewport of [
  { width: 1180, height: 820 },
  { width: 820, height: 1180 },
  { width: 375, height: 812 },
]) {
  test(`live bar: pause next to the state at ${viewport.width} px`, async ({ page }) => {
    const problems = watchConsole(page);
    await page.setViewportSize(viewport);
    await page.goto('/');
    await signIn(page);
    await page.goto('/live');
    await expect(page.locator('[data-live-status-text]')).toHaveText('Live');
    await page.getByRole('button', { name: 'Pause' }).click();
    await expect(page.locator('[data-live-status-text]')).toHaveText('Paused');
    const box = await page.locator('.live-bar').evaluate((bar) => {
      const rect = (selector) => bar.querySelector(selector).getBoundingClientRect();
      const pause = rect('[data-live-pause]');
      const state = rect('[data-live-status]');
      const count = rect('[data-live-count]');
      const own = bar.getBoundingClientRect();
      return {
        pauseFirst: pause.right <= state.left,
        countRight: Math.abs(own.right - count.right) < 20,
        oneLine: Math.abs((pause.top + pause.bottom) / 2 - (count.top + count.bottom) / 2) < 4,
        inside: pause.left >= own.left && count.right <= own.right,
      };
    });
    expect(box.pauseFirst).toBe(true);
    expect(box.countRight).toBe(true);
    expect(box.inside).toBe(true);
    if (viewport.width >= 820) expect(box.oneLine).toBe(true);
    expect(problems).toEqual([]);
  });
}

test('the stored dark theme applies before app.js runs (no flash)', async ({ page }) => {
  await page.goto('/');
  await signIn(page);
  await page.evaluate(() => localStorage.setItem('phylax-syslog-theme', 'dark'));
  // Without app.js only the blocking theme.js in <head> can set the theme.
  await page.route('**/static/app.js*', (route) => route.abort());
  await page.goto('/messages', { waitUntil: 'domcontentloaded' });
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await page.evaluate(() => localStorage.removeItem('phylax-syslog-theme'));
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/hosts', { waitUntil: 'domcontentloaded' });
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
});

for (const scheme of ['light', 'dark']) {
  test(`colour contrast in the ${scheme} theme (axe-core)`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: scheme });
    await page.goto('/');
    await signIn(page);
    const problems = [];
    for (const path of pages) {
      await page.goto(path);
      await page.waitForTimeout(400);
      await expect(page.locator('html')).toHaveAttribute('data-theme', scheme);
      if (path === '/messages') await openUserMenu(page);
      const results = await new AxeBuilder({ page }).withRules(['color-contrast']).analyze();
      const violations = results.violations.flatMap((v) =>
        v.nodes.map((n) => `${n.target.join(' ')}: ${n.failureSummary.split('\n').pop().trim()}`),
      );
      if (violations.length) problems.push(`${path}: ${violations.join(' | ')}`);
      // axe-core cannot decide some nodes (semi-transparent or overlapping
      // grounds). wcag-contrast.spec.js measures every visible text node as
      // painted, so such a node is covered when it holds text of its own;
      // one without (text only from CSS content) is not, and fails (A-3).
      const incomplete = results.incomplete.flatMap((v) => v.nodes.map((n) => n.target[0]));
      const uncovered = await page.evaluate((targets) => {
        const out = [];
        for (const target of targets) {
          const el = document.querySelector(target);
          if (!el) continue;
          const own = [...el.childNodes].some((n) => n.nodeType === 3 && n.textContent.trim());
          const inner = el.querySelector('*') && el.textContent.trim();
          if (!own && !inner) out.push(target);
        }
        return out;
      }, incomplete);
      if (uncovered.length) problems.push(`${path}: not measured: ${uncovered.join(' | ')}`);
    }
    expect(problems).toEqual([]);
  });
}

test.describe('phone header, drawer and account sheet (S-6a)', () => {
  test.use({ viewport: { width: 375, height: 812 } });

  test('the drawer lists the pages and closes', async ({ page }) => {
    const problems = watchConsole(page);
    await page.goto('/messages');
    await signIn(page);
    await expect(page.locator('.tb')).toBeHidden();
    await expect(page.locator('.ph-title')).toHaveText('Messages');

    const burger = page.getByRole('button', { name: 'Open navigation' });
    const drawer = page.getByRole('dialog', { name: 'Navigation' });
    await burger.click();
    await expect(drawer).toBeVisible();
    await expect(drawer.getByRole('link', { name: 'Messages' })).toHaveAttribute(
      'aria-current',
      'page',
    );
    // Escape closes it and gives the focus back to the menu button.
    await page.keyboard.press('Escape');
    await expect(drawer).toBeHidden();
    await expect(burger).toBeFocused();

    // The close button and the backdrop close it too.
    await burger.click();
    await drawer.getByRole('button', { name: 'Close navigation' }).click();
    await expect(drawer).toBeHidden();
    await burger.click();
    await page.mouse.click(360, 400); // beside the 300 px drawer
    await expect(drawer).toBeHidden();

    // A page from the drawer: boosted navigation, the drawer is gone.
    await burger.click();
    await drawer.getByRole('link', { name: 'Hosts' }).click();
    await expect(page.getByRole('heading', { name: 'Hosts' })).toBeVisible();
    await expect(page.locator('.ph-title')).toHaveText('Hosts');
    await expect(page.locator('dialog[open]')).toHaveCount(0);
    expect(problems).toEqual([]);
  });

  test('the account sheet and the drawer share the theme and sign out', async ({ page }) => {
    await page.goto('/');
    await signIn(page);
    await page.getByRole('button', { name: 'Account: alice' }).click();
    const sheet = page.getByRole('dialog', { name: 'Account' });
    await expect(sheet).toBeVisible();
    await expect(sheet.getByText('syslog-viewer')).toBeVisible();
    await sheet.getByRole('button', { name: 'Dark' }).click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await page.keyboard.press('Escape');

    await page.getByRole('button', { name: 'Open navigation' }).click();
    const drawer = page.getByRole('dialog', { name: 'Navigation' });
    await expect(drawer.getByRole('button', { name: 'Dark' })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    await drawer.getByRole('button', { name: 'Auto' }).click();
    await drawer.getByRole('button', { name: 'Sign out' }).click();
    await expect(page.getByRole('heading', { name: 'Sign in', exact: true })).toBeVisible();
  });
});

test.describe('phone without JavaScript (S-6)', () => {
  test.use({ viewport: { width: 375, height: 812 }, javaScriptEnabled: false });

  test('the pages stay in the row that scrolls sideways', async ({ page }) => {
    await page.goto('/hosts');
    await signIn(page);
    await expect(page.locator('.ph')).toBeHidden();
    await expect(page.getByRole('navigation', { name: 'Main' })).toBeVisible();
    await page
      .getByRole('navigation', { name: 'Main' })
      .getByRole('link', { name: 'Live' })
      .click();
    await expect(page.getByRole('heading', { name: 'Live' })).toBeVisible();
  });
});
