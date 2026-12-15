// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Contrast as in TasmoFleet (A-3 of docs/requirements/responsive-web-gui-v0.6.md,
// #148), in both themes at 1180 and 375 px:
// - every visible text run of every page and state, 4.5:1 (3:1 large text);
// - the boundary of every control that draws one, 3:1 (WCAG 1.4.11);
// - the focus ring of every Tab stop, 3:1.
// Pages: those of the visual list, sign-in, access denied, the delete dialog,
// the user menu, drawer and account sheet; the live view in Live, Paused with
// held messages, Reconnecting, Disconnected and with an expanded row;
// /messages with one message per severity level.
//
// Runs last in the chromium project (file name): it adds messages.

const { test, expect } = require('@playwright/test');
const { addMessage, openUserMenu, signIn, watchConsole } = require('./helpers');
const {
  boundaries,
  focusRings,
  lowContrast,
  textRuns,
  weakBoundaries,
  weakRings,
} = require('./contrast');

const controls =
  'button, input:not([type="hidden"]):not([type="radio"]):not([type="checkbox"]), select, textarea, summary, a.button, .seg';

// Taken over from TasmoFleet at the reference commit (D-16), listed in the
// test report: the user menu button keeps TasmoFleet's hairline (--line, as
// --color-border there): avatar, name and caret name it, no outline is
// needed to find it. The checked segment of the theme control is surface-3,
// TasmoFleet's "Selected" rule for segmented controls; the frame of the
// control (.seg) is measured, its state is aria-pressed and, for Auto, the
// line "Auto follows your system". The filled delete button
// (--bad-solid, TasmoFleet --color-danger-solid) is 2.54:1 on the dark
// card: TasmoFleet design-references.md row 35 keeps it, because the button
// is identified by its label (7.02:1, measured as text), so WCAG 1.4.11 does
// not apply to its edge.
const exempt = (b) =>
  b.where.startsWith('summary.um-btn') || b.inSeg || b.where.startsWith('button.danger');

const severityHost = 'e2e-contrast';

async function measure(page, label) {
  const problems = [];
  // no hover left over from the last click
  await page.mouse.move(0, 0);
  const text = lowContrast(await textRuns(page, 'body'));
  if (text.length) problems.push(`${label} text: ${text.join(' | ')}`);
  const edge = weakBoundaries(await boundaries(page, 'body', controls), exempt);
  if (edge.length) problems.push(`${label} boundary: ${edge.join(' | ')}`);
  return problems;
}

for (const scheme of ['light', 'dark']) {
  for (const viewport of [
    { width: 1180, height: 820 },
    { width: 375, height: 812 },
  ]) {
    test.describe(`${scheme} theme at ${viewport.width} px`, () => {
      test.use({ colorScheme: scheme, viewport });

      test('pages, menus and dialogs', async ({ page, request }) => {
        test.setTimeout(90_000);
        const console = watchConsole(page);
        const problems = [];

        await page.goto('/');
        problems.push(...(await measure(page, 'sign-in')));
        await signIn(page, 'bob');
        await expect(page.getByRole('heading', { name: 'Access denied' })).toBeVisible();
        problems.push(...(await measure(page, 'access denied')));
        await page.getByLabel('Access denied').getByRole('button', { name: 'Sign out' }).click();

        // one message per severity level (0-7) for the badges
        for (let level = 0; level <= 7; level++) {
          await addMessage(request, severityHost, level, `E2E contrast level ${level}`);
        }
        await page.goto('/');
        await signIn(page);
        await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
        for (const path of [
          '/',
          `/messages?host=${severityHost}&range=all`,
          '/messages',
          '/messages/10',
          '/hosts',
          '/service',
        ]) {
          await page.goto(path);
          await page.waitForTimeout(400);
          await expect(page.locator('html')).toHaveAttribute('data-theme', scheme);
          problems.push(...(await measure(page, path)));
          if (path.includes(severityHost)) {
            const levels = await page.locator('.message-table .severity').allTextContents();
            expect(new Set(levels.map((l) => l.trim())).size).toBe(8);
          }
        }

        // the delete dialog of the hosts page
        await page.goto('/hosts');
        await page.getByRole('button', { name: 'Delete host nas' }).click();
        const dialog = page.getByRole('dialog', { name: 'Delete host' });
        await expect(dialog).toBeVisible();
        problems.push(...(await measure(page, 'delete dialog')));
        await dialog.getByRole('button', { name: 'Cancel' }).click();

        // user menu, or drawer and account sheet on the phone
        if (viewport.width >= 720) {
          await openUserMenu(page);
          problems.push(...(await measure(page, 'user menu')));
        } else {
          await page.getByRole('button', { name: 'Open navigation' }).click();
          await expect(page.getByRole('dialog', { name: 'Navigation' })).toBeVisible();
          problems.push(...(await measure(page, 'drawer')));
          await page.keyboard.press('Escape');
          await page.getByRole('button', { name: 'Account: alice' }).click();
          await expect(page.getByRole('dialog', { name: 'Account' })).toBeVisible();
          problems.push(...(await measure(page, 'account sheet')));
        }
        expect(problems).toEqual([]);
        expect(console).toEqual([]);
      });

      test('live view in every state', async ({ page, request }) => {
        test.setTimeout(60_000);
        const problems = [];
        const status = page.locator('[data-live-status-text]');
        await page.goto('/');
        await signIn(page);

        await page.goto('/live');
        await expect(status).toHaveText('Live');
        problems.push(...(await measure(page, 'live')));

        // an expanded row (M-5)
        const toggle = page.locator('[data-live-rows] tr').first().locator('[data-expand]');
        await toggle.click();
        await expect(toggle).toHaveAttribute('aria-expanded', 'true');
        problems.push(...(await measure(page, 'live, row expanded')));
        await toggle.click();

        // paused with held messages (R-8)
        await page.locator('[data-live-pause]').click();
        await addMessage(request, severityHost, 3, 'E2E contrast while paused');
        await expect(page.locator('[data-live-pending]')).toBeVisible();
        problems.push(...(await measure(page, 'live, paused')));

        // Connecting: the stream does not answer. Reconnecting… is drawn
        // the same way (text and colours of .live-status); only its dot is
        // amber, and a dot next to a word needs no contrast (TasmoFleet row 50).
        await page.route('**/live/stream**', () => {});
        await page.goto('/live');
        await expect(status).toHaveText('Connecting…');
        problems.push(...(await measure(page, 'live, connecting')));
        await page.unroute('**/live/stream**');

        // Disconnected: the server refuses the stream.
        await page.route('**/live/stream**', (route) =>
          route.fulfill({ status: 503, contentType: 'text/plain', body: 'unavailable' }),
        );
        await page.goto('/live');
        await expect(status).toHaveText('Disconnected');
        await expect(page.getByRole('button', { name: 'Reconnect', exact: true })).toBeVisible();
        problems.push(...(await measure(page, 'live, disconnected')));
        await page.unroute('**/live/stream**');

        expect(problems).toEqual([]);
      });

      test('focus ring of every Tab stop', async ({ page }) => {
        test.setTimeout(90_000);
        const problems = [];
        await page.goto('/');
        let rings = weakRings(await focusRings(page, 20));
        if (rings.length) problems.push(`sign-in: ${rings.join(' | ')}`);
        await signIn(page);
        await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
        for (const path of ['/', '/messages', '/live', '/hosts', '/service', '/messages/10']) {
          await page.goto(path);
          await page.waitForTimeout(300);
          rings = weakRings(await focusRings(page));
          if (rings.length) problems.push(`${path}: ${rings.join(' | ')}`);
        }
        expect(problems).toEqual([]);
      });
    });
  }
}
