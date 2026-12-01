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

async function addMessage(request, host, severity, text) {
  const response = await request.post(`${mock}/test/messages`, {
    form: { host, severity: String(severity), text },
  });
  expect(response.ok()).toBeTruthy();
}

async function providerLogouts(request) {
  const response = await request.get(`${mock}/test/logouts`);
  expect(response.ok()).toBeTruthy();
  return response.json();
}

function nav(page, name) {
  return page
    .locator('aside[aria-label="Main navigation"]')
    .getByRole('link', { name, exact: true });
}

module.exports = { watchConsole, signIn, addMessage, providerLogouts, nav };
