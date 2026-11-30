// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import os from 'os';
import path from 'path';
import LogRetention from '../src/syslog/logRetention.js';

describe('LogRetention', () => {
  let logDir;
  // Local noon, so date arithmetic is independent of the test machine's time zone
  const now = new Date(2026, 10, 30, 12, 0, 0); // 2026-11-30

  const touch = (name) => fs.writeFileSync(path.join(logDir, name), 'x');
  const files = () => fs.readdirSync(logDir).sort();

  beforeEach(() => {
    logDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-retention-'));
  });

  afterEach(() => {
    fs.rmSync(logDir, { recursive: true, force: true });
  });

  test('deletes rotated files and archives older than the retention period', async () => {
    [
      'host1.log', // active file, never deleted
      'host1.2026-10-30.log.zip', // 31 days old -> deleted
      'host1.2026-10-30.1.log.zip', // 31 days old, second rotation -> deleted
      'host1.2026-10-29.log', // old rotated file that was never compressed -> deleted
      'host1.2026-10-31.log.zip', // exactly 30 days old -> kept
      'host1.2026-11-29.log.zip', // yesterday -> kept
      '10.0.0.5.2025-01-01.log.zip', // IP as hostname, very old -> deleted
      'notes.txt', // unrelated file -> kept
    ].forEach(touch);

    const retention = new LogRetention({ syslogLogDir: logDir, syslogLogRetentionDays: 30 });
    const deleted = await retention.cleanup(now);

    expect(deleted.sort()).toEqual([
      '10.0.0.5.2025-01-01.log.zip',
      'host1.2026-10-29.log',
      'host1.2026-10-30.1.log.zip',
      'host1.2026-10-30.log.zip',
    ]);
    expect(files()).toEqual([
      'host1.2026-10-31.log.zip',
      'host1.2026-11-29.log.zip',
      'host1.log',
      'notes.txt',
    ]);
  });

  test('ignores directories', async () => {
    fs.mkdirSync(path.join(logDir, 'archive.2020-01-01.log.zip'));

    const retention = new LogRetention({ syslogLogDir: logDir, syslogLogRetentionDays: 1 });
    const deleted = await retention.cleanup(now);

    expect(deleted).toEqual([]);
    expect(files()).toEqual(['archive.2020-01-01.log.zip']);
  });

  test('keeps everything when retention is 0 (disabled)', async () => {
    touch('host1.2000-01-01.log.zip');

    const retention = new LogRetention({ syslogLogDir: logDir, syslogLogRetentionDays: 0 });
    retention.start();
    const deleted = await retention.cleanup(now);
    retention.stop();

    expect(retention.task).toBeNull();
    expect(deleted).toEqual([]);
    expect(files()).toEqual(['host1.2000-01-01.log.zip']);
  });

  test('start() cleans up immediately and schedules a daily run; stop() removes it', async () => {
    touch('host1.2000-01-01.log.zip');

    const retention = new LogRetention({ syslogLogDir: logDir, syslogLogRetentionDays: 30 });
    retention.start();
    try {
      expect(retention.task).not.toBeNull();
      expect(retention.task.getNextRun()).toBeInstanceOf(Date);

      // The initial cleanup runs asynchronously
      for (let i = 0; i < 50 && files().length > 0; i += 1) {
        await new Promise((resolve) => setTimeout(resolve, 20));
      }
      expect(files()).toEqual([]);
    } finally {
      retention.stop();
    }

    expect(retention.task).toBeNull();
  });
});
