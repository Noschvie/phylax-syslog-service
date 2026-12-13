// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

const { expect } = require('@playwright/test');

const mock = 'http://127.0.0.1:4174';

// Collects console errors and CSP violations; tests assert it stays empty.
// Not counted: the expected 401/403 of the sign-in and access-denied pages,
// and resources of the Keycloak test double (it has no favicon).
function watchConsole(page) {
  const problems = [];
  page.on('console', (message) => {
    if (message.type() !== 'error') return;
    const text = message.text();
    const url = message.location().url || '';
    if (
      text.startsWith('Failed to load resource') &&
      (url.startsWith('http://127.0.0.1:4174/') || /status of 40[13] /.test(text))
    )
      return;
    problems.push(`${text} (${url})`);
  });
  page.on('pageerror', (error) => problems.push(String(error)));
  return problems;
}

async function signIn(page, username = 'alice') {
  await page.getByRole('link', { name: 'Sign in with Keycloak' }).click();
  await expect(page.getByRole('heading', { name: 'Test Keycloak' })).toBeVisible();
  await page.getByLabel('Username').fill(username);
  await page.getByLabel('Password').fill('test-password');
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
}

// Adds a message; tag defaults to "e2e" (seed insert).
async function addMessage(request, host, severity, text, tag) {
  const response = await request.post(`${mock}/test/messages`, {
    form: { host, severity: String(severity), text, ...(tag ? { tag } : {}) },
  });
  expect(response.ok()).toBeTruthy();
}

async function providerLogouts(request) {
  const response = await request.get(`${mock}/test/logouts`);
  expect(response.ok()).toBeTruthy();
  return response.json();
}

async function serviceDeletions(request) {
  const response = await request.get(`${mock}/test/deletions`);
  expect(response.ok()).toBeTruthy();
  return response.json();
}

async function clearServiceDeletions(request) {
  const response = await request.delete(`${mock}/test/deletions`);
  expect(response.ok()).toBeTruthy();
}

// Deletes host through the dialog of the hosts page with the given variant
// ('Delete messages' or 'Remove host completely'); returns the dialog.
async function deleteHost(page, host, variant) {
  const row = page.locator('.host-table tbody tr', {
    has: page.getByRole('link', { name: host, exact: true }),
  });
  await row.getByRole('button', { name: `Delete host ${host}` }).click();
  const dialog = page.getByRole('dialog', { name: 'Delete host' });
  await expect(dialog).toBeVisible();
  await expect(dialog.locator('[data-field="hostname"]')).toHaveText(host);
  await dialog.getByRole('radio', { name: variant }).check();
  await dialog.getByRole('button', { name: 'Delete', exact: true }).click();
  await expect(dialog).toBeHidden();
  return dialog;
}

// A page of the top bar (header navigation "Main").
function nav(page, name) {
  return page
    .locator('header.top')
    .getByRole('navigation', { name: 'Main' })
    .getByRole('link', { name, exact: true });
}

// htmx restores history asynchronously when its history cache is disabled.
async function restoreHistory(page, direction) {
  await page.evaluate(() => {
    window.historyRestored = false;
    document.addEventListener('htmx:historyRestore', () => (window.historyRestored = true), {
      once: true,
    });
  });
  if (direction === 'back') await page.goBack();
  else await page.goForward();
  await expect.poll(() => page.evaluate(() => window.historyRestored)).toBe(true);
}

// Opens the user menu at the right end of the top bar.
async function openUserMenu(page) {
  const menu = page.locator('details.usermenu');
  if (!(await menu.evaluate((el) => el.open))) await menu.locator('summary').click();
  return menu;
}

// Signs out through the user menu.
async function signOut(page) {
  const menu = await openUserMenu(page);
  await menu.getByRole('button', { name: 'Sign out' }).click();
}

module.exports = {
  openUserMenu,
  signOut,
  watchConsole,
  signIn,
  addMessage,
  providerLogouts,
  serviceDeletions,
  clearServiceDeletions,
  deleteHost,
  nav,
  restoreHistory,
};
