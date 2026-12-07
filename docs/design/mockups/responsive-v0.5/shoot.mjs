import { chromium } from 'playwright-core';
// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Screenshots of the mockups (README.md). Needs playwright-core and a Chrome:
//   npm i --no-save playwright-core
//   CHROME=/usr/bin/google-chrome TASMOFLEET_DIR=../tasmofleet node shoot.mjs
// TASMOFLEET_DIR is a checkout of hellwand/tasmofleet at commit 7431709; without it
// the two TasmoFleet reference screenshots are skipped.
import { readFileSync, writeFileSync, mkdtempSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { tmpdir } from 'node:os';
import { fileURLToPath } from 'node:url';
const dir = dirname(fileURLToPath(import.meta.url));
const out = dir + '/screenshots';
const V = { 720: 900, 1920: 1080, 1366: 768, 1180: 820, 820: 1180, 375: 812 };
const shots = [
  // [file, width, theme, name]
  ['messages.html', 1920, 'light', 'messages-1920-light'],
  ['messages.html', 1366, 'light', 'messages-1366-light'],
  ['messages.html', 1180, 'light', 'messages-1180-light'],
  ['messages.html', 820, 'light', 'messages-820-light'],
  ['messages.html', 375, 'light', 'messages-375-light'],
  ['messages.html', 1180, 'dark', 'messages-1180-dark'],
  ['live.html', 1920, 'light', 'live-1920-light'],
  ['live.html', 1180, 'light', 'live-1180-light'],
  ['live.html', 820, 'light', 'live-820-light'],
  ['live.html', 820, 'dark', 'live-820-dark'],
  ['menu.html', 1366, 'light', 'menu-1366-light'],
  ['menu.html', 1366, 'dark', 'menu-1366-dark'],
  ['menu-no-sign-in.html', 1180, 'light', 'menu-no-sign-in-1180-light'],
  ['menu.html', 375, 'light', 'menu-375-light'],
  ['current-messages.html', 1920, 'light', 'current-messages-1920-light'],
  ['current-messages.html', 1180, 'light', 'current-messages-1180-light'],
  ['current-messages.html', 820, 'light', 'current-messages-820-light'],
  ['current-live.html', 820, 'light', 'current-live-820-light'],
  ['current-messages.html', 375, 'light', 'current-messages-375-light'],
];
const browser = await chromium.launch({ executablePath: process.env.CHROME || undefined });
const errors = [];
async function shot(url, w, theme, name, fn) {
  const page = await browser.newPage({
    viewport: { width: w, height: V[w] },
    deviceScaleFactor: 1,
  });
  page.on('console', (m) => {
    if (m.type() === 'error') errors.push(name + ': ' + m.text());
  });
  page.on('requestfailed', (r) => errors.push(name + ': failed ' + r.url()));
  await page.goto(url);
  await page.evaluate((t) => document.documentElement.setAttribute('data-theme', t), theme);
  if (w <= 1100)
    await page.evaluate(() =>
      document.querySelectorAll('details.filter-panel').forEach((d) => d.removeAttribute('open')),
    );
  if (fn) await fn(page);
  await page.evaluate(() => document.fonts.ready);
  const m = await page.evaluate(() => ({
    sw: document.scrollingElement.scrollWidth,
    cw: document.scrollingElement.clientWidth,
    tb: document.querySelector('.tb-in')?.getBoundingClientRect().height,
  }));
  await page.screenshot({ path: `${out}/${name}.png` });
  await page.close();
  return { name, hscroll: m.sw > m.cw, tb: m.tb };
}
const res = [];
for (const [f, w, t, n] of shots) res.push(await shot('file://' + dir + '/' + f, w, t, n));
if (process.env.TASMOFLEET_DIR) {
  const css = 'file://' + resolve(process.env.TASMOFLEET_DIR, 'internal/web/static/app.css');
  const tf = readFileSync(join(dir, 'tasmofleet-reference.html'), 'utf8').replace(
    'TASMOFLEET_CSS',
    css,
  );
  const tmp = mkdtempSync(join(tmpdir(), 'tf-ref-'));
  writeFileSync(join(tmp, 'closed.html'), tf.replace('OPEN_ATTR', ''));
  writeFileSync(join(tmp, 'open.html'), tf.replace('OPEN_ATTR', 'open'));
  res.push(
    await shot('file://' + join(tmp, 'open.html'), 1366, 'light', 'tasmofleet-ref-1366-light'),
  );
  res.push(
    await shot('file://' + join(tmp, 'closed.html'), 375, 'light', 'tasmofleet-ref-375-light'),
  );
}
// top bar fits on one line at exactly 45rem
res.push(await shot('file://' + dir + '/messages.html', 720, 'light', 'messages-720-light'));
await browser.close();
for (const r of res)
  console.log(
    r.name.padEnd(32),
    r.hscroll ? 'HORIZONTAL PAGE SCROLL' : 'ok',
    r.tb ? 'top bar ' + r.tb + ' px' : '',
  );
if (errors.length) {
  console.log(errors.join('\n'));
  process.exitCode = 1;
}
