// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Tags per host in the hosts list (#183): label for one tag, disclosure with
// tag rows for more, "+n more" after ten tags, links to the messages of a
// host and tag, sorting with the tag rows, the stored expansion, phone
// layout and contrast of the expanded state.
//
// Runs after flows and responsive (file name): it adds a host with twelve
// tags, which would change their host counts.

const { test, expect } = require('@playwright/test');
const { default: AxeBuilder } = require('@axe-core/playwright');
const { addMessage, signIn, watchConsole } = require('./helpers');
const { lowContrast, textRuns } = require('./contrast');

const manyTags = 'e2e-tags';

const group = (page, host) => page.locator(`tbody.host-group[data-hostname="${host}"]`);
const toggleOf = (page, host) => group(page, host).locator('button[data-tag-toggle]');
const tagRows = (page, host) => group(page, host).locator('tr.tag-row:not(.tag-more-row)');

test.beforeAll(async ({ request }) => {
  // twelve tags, t01 the oldest
  for (let i = 1; i <= 12; i++) {
    await addMessage(request, manyTags, 6, `E2E tag ${i}`, `t${String(i).padStart(2, '0')}`);
  }
});

test('one tag is a label, more tags open and close with mouse and keyboard', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/hosts');
  await signIn(page);
  await expect(page.getByRole('heading', { name: 'Hosts' })).toBeVisible();

  await expect(group(page, 'tasmota-9FBF00').locator('.tag-label')).toHaveText('tasmota');
  await expect(toggleOf(page, 'tasmota-9FBF00')).toHaveCount(0);
  await expect(group(page, '192.168.1.30').locator('.tag-label')).toHaveText('(no tag)');

  const toggle = page.getByRole('button', { name: '4 tags of nas' });
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(tagRows(page, 'nas').first()).toBeHidden();

  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');
  await expect(tagRows(page, 'nas')).toHaveCount(4);
  for (const row of await tagRows(page, 'nas').all()) await expect(row).toBeVisible();
  // most recently seen first
  await expect(tagRows(page, 'nas').locator('.tag-link')).toHaveText([
    'backup',
    'systemd',
    'smartd',
    'cron',
  ]);

  // keyboard: Enter and Space on the focused button
  await toggle.focus();
  await page.keyboard.press('Enter');
  await expect(toggle).toHaveAttribute('aria-expanded', 'false');
  await expect(tagRows(page, 'nas').first()).toBeHidden();
  await page.keyboard.press('Space');
  await expect(toggle).toHaveAttribute('aria-expanded', 'true');

  // the expansion is remembered across a reload
  await page.reload();
  await expect(page.getByRole('button', { name: '4 tags of nas' })).toHaveAttribute(
    'aria-expanded',
    'true',
  );
  await expect(tagRows(page, 'nas').first()).toBeVisible();

  // sorting moves the tag rows with their host
  await page.getByRole('button', { name: 'HOST', exact: true }).click();
  const hostRow = group(page, 'nas').locator('tr.host-row');
  await expect(hostRow.locator('xpath=following-sibling::tr[1]')).toHaveClass(/tag-row/);
  const order = await page
    .locator('tbody.host-group')
    .evaluateAll((groups) => groups.map((g) => g.dataset.hostname));
  expect(order).toEqual(
    [...order].sort((a, b) =>
      a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' }),
    ),
  );

  await page.getByRole('button', { name: '4 tags of nas' }).click();
  expect(problems).toEqual([]);
});

test('a tag link opens the messages of the host and tag', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/hosts');
  await signIn(page);
  await page.getByRole('button', { name: '4 tags of nas' }).click();
  await page.getByRole('link', { name: 'Messages of nas with tag backup' }).click();
  await expect(page).toHaveURL(/\/messages\?host=nas&range=[0-9a-z]+&tag=backup$/);
  await expect(page.getByRole('textbox', { name: 'Tag' })).toHaveValue('backup');
  await expect(page.locator('.message-table tbody tr')).toHaveCount(1);
  await expect(page.locator('.message-table tbody')).toContainText('backup');

  // the host without tag: tag=- selects messages without tag
  await page.goto('/hosts');
  await page.getByRole('link', { name: '192.168.1.30' }).first().waitFor();
  await page.goto('/messages?host=192.168.1.30&range=all&tag=-');
  await expect(page.locator('.message-table tbody tr')).toHaveCount(1);
  await expect(
    page.getByText('All messages from 192.168.1.30, no tag, newest first.'),
  ).toBeVisible();

  // the tag field can be cleared like the other filters
  await page.getByRole('textbox', { name: 'Tag' }).fill('');
  await page.getByRole('button', { name: 'Apply' }).click();
  await expect(page).not.toHaveURL(/tag=-/);
  // back to the hosts page: the nas rows are still open
  await page.goto('/hosts');
  await page.getByRole('button', { name: '4 tags of nas' }).click();
  expect(problems).toEqual([]);
});

test('more than ten tags end with +n more', async ({ page }) => {
  const problems = watchConsole(page);
  await page.goto('/hosts');
  await signIn(page);
  const toggle = page.getByRole('button', { name: `12 tags of ${manyTags}` });
  await toggle.click();
  const visible = tagRows(page, manyTags).filter({ visible: true });
  await expect(visible).toHaveCount(10);
  await expect(visible.locator('.tag-link').first()).toHaveText('t12');

  const more = page.getByRole('button', { name: '+2 more' });
  await more.click();
  await expect(visible).toHaveCount(12);
  await expect(more).toBeHidden();
  // focus moves to the first revealed tag
  await expect(page.locator(':focus')).toHaveText('t02');

  await toggle.click();
  await expect(visible).toHaveCount(0);
  expect(problems).toEqual([]);
});

test.describe('phone', () => {
  test.use({ viewport: { width: 375, height: 812 } });

  test('tag rows show count and age below the tag without scrolling', async ({ page }) => {
    const problems = watchConsole(page);
    await page.goto('/hosts');
    await signIn(page);
    await page.getByRole('button', { name: '4 tags of nas' }).click();
    const row = tagRows(page, 'nas').first();
    await expect(row.locator('.tag-phone-meta')).toBeVisible();
    await expect(row.locator('.tag-phone-meta')).toHaveText(/^1 message · /);
    // tag, count and age lie within the viewport
    const box = await row.locator('td.col-host').boundingBox();
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(375);
    // the page itself does not scroll sideways (L-3)
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - window.innerWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
    // 44 px hit areas (T-1): the link and the widened button
    const link = await row.locator('.tag-link').boundingBox();
    expect(link.height).toBeGreaterThanOrEqual(43.5);
    const hit = await page.getByRole('button', { name: '4 tags of nas' }).evaluate((el) => {
      const before = getComputedStyle(el, '::before');
      return el.getBoundingClientRect().height - parseFloat(before.top) - parseFloat(before.bottom);
    });
    expect(hit).toBeGreaterThanOrEqual(43.5);
    await page.getByRole('button', { name: '4 tags of nas' }).click();
    expect(problems).toEqual([]);
  });
});

// Contrast of the expanded state, both themes: axe-core and the text runs of
// contrast.js (as wcag-contrast.spec.js) on the hosts table.
for (const scheme of ['light', 'dark']) {
  test.describe(`${scheme} theme`, () => {
    test.use({ colorScheme: scheme });

    test('expanded tag rows have enough contrast', async ({ page }) => {
      await page.goto('/hosts');
      await signIn(page);
      await page.getByRole('button', { name: '4 tags of nas' }).click();
      await page.getByRole('button', { name: `12 tags of ${manyTags}` }).click();
      await expect(tagRows(page, 'nas').first()).toBeVisible();
      await page.mouse.move(0, 0);
      await expect(page.locator('html')).toHaveAttribute('data-theme', scheme);

      const results = await new AxeBuilder({ page })
        .include('.host-table')
        .withRules(['color-contrast'])
        .analyze();
      expect(results.violations.map((v) => v.nodes.map((n) => n.target.join(' ')))).toEqual([]);
      expect(lowContrast(await textRuns(page, '.host-table'))).toEqual([]);

      await page.getByRole('button', { name: '4 tags of nas' }).click();
      await page.getByRole('button', { name: `12 tags of ${manyTags}` }).click();
    });
  });
}
