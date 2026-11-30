#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Create the contract fixture database: a message store written by the real
 * DatabaseWriter with a fixed set of messages. The Phylax Syslog Viewer tests
 * read it, so a schema change that breaks the viewer fails CI.
 *
 * Usage: node scripts/create-fixture-db.js [output.db]   (default: build/fixture/syslog.db)
 *
 * The content is deterministic (fixed times, fixed order). Keep
 * FIXTURE_SUMMARY in sync when changing the messages; tests check it.
 */

import fs from 'fs';
import path from 'path';
import DatabaseWriter from '../src/db/databaseWriter.js';
import SyslogMessage from '../src/syslog/syslogMessage.js';

// Reception times: 1 December 2026, 10:00 UTC, one minute apart per message
const BASE_TIME = Date.UTC(2026, 11, 1, 10, 0, 0);

export const FIXTURE_MESSAGES = [
  // [minutes after BASE_TIME, sender, raw datagram]
  [
    0,
    '192.168.1.21',
    '<134>1 2026-12-01T11:00:00.250+01:00 tasmota-9FBF00 tasmota - - - MQT: tele/tasmota_9FBF00/STATE = {"POWER":"ON"}',
  ],
  [
    1,
    '192.168.1.21',
    '<134>1 2026-12-01T11:01:00.000+01:00 tasmota-9FBF00 tasmota - - - WIF: link down',
  ],
  [
    2,
    '192.168.1.22',
    '<131>1 2026-12-01T10:02:00Z tasmota-A1B2C3 tasmota - - - APP: Restart reason: exception',
  ],
  [
    3,
    '192.168.1.5',
    '<165>1 2026-12-01T10:03:00.003Z router evntslog - ID47 [exampleSDID@32473 iut="3" eventSource="Application"] An application event log entry',
  ],
  [4, '192.168.1.5', '<0>Dec  1 11:04:00 router kernel: Kernel panic - not syncing'],
  [
    5,
    '192.168.1.10',
    '<12>Dec  1 11:05:00 nas smartd[812]: Device: /dev/sda, SMART Prefailure Attribute changed',
  ],
  [6, '192.168.1.10', '<30>Dec  1 11:06:00 nas systemd[1]: Started Daily backup.'],
  [
    7,
    '192.168.1.10',
    '<14>2026-12-01 11:07:00,123 nas backup: Backup finished\nfiles: 1234\nsize: 5 GB',
  ],
  [8, '192.168.1.30', 'plain text without syslog header'],
  [9, '192.168.1.31', '<15>Dec  1 11:09:00 kitchen-display app: Grüße aus der Küche – ✓'],
  [
    10,
    '192.168.1.5',
    '<11>Dec  1 11:10:00 router dnsmasq[455]: failed to access /etc/hosts: Permission denied',
  ],
  [
    11,
    '192.168.1.21',
    '<135>1 2026-12-01T11:11:00+01:00 tasmota-9FBF00 tasmota - - - DBG: free heap 21544',
  ],
  // Previous day, for time-range filters
  [-1440, '192.168.1.10', '<14>Nov 30 11:00:00 nas cron: daily job started'],
  [-1439, '192.168.1.5', '<13>Nov 30 11:01:00 router ntpd: time synchronized'],
];

export const FIXTURE_SUMMARY = {
  messages: 14,
  hosts: 6, // tasmota-9FBF00, tasmota-A1B2C3, router, nas, kitchen-display, 192.168.1.30 (fallback)
  formats: { rfc5424: 5, rfc3164: 7, phylax: 1, fallback: 1 },
};

export function createFixtureDb(outputPath) {
  // RFC 3164 timestamps carry no zone and are read as local time: use UTC so
  // the fixture is the same on every machine
  const previousTz = process.env.TZ;
  process.env.TZ = 'UTC';
  try {
    writeFixture(outputPath);
  } finally {
    if (previousTz === undefined) delete process.env.TZ;
    else process.env.TZ = previousTz;
  }
}

function writeFixture(outputPath) {
  for (const suffix of ['', '-wal', '-shm']) {
    fs.rmSync(`${outputPath}${suffix}`, { force: true });
  }
  fs.mkdirSync(path.dirname(path.resolve(outputPath)), { recursive: true });

  const writer = new DatabaseWriter({
    syslogDbPath: outputPath,
    syslogDbFlushInterval: 3600000,
    syslogDbRetentionDays: 0, // keep the fixed, old times
  });
  writer.start();
  // Insert in reception order, so ids follow time
  const ordered = [...FIXTURE_MESSAGES].sort((a, b) => a[0] - b[0]);
  for (const [minutes, sender, raw] of ordered) {
    const receptionTime = new Date(BASE_TIME + minutes * 60000);
    writer.add(new SyslogMessage(raw, receptionTime, sender));
  }
  writer.stop(); // writes and checkpoints the WAL into the file
}

if (
  process.argv[1] &&
  path.resolve(process.argv[1]) === path.resolve(new URL(import.meta.url).pathname)
) {
  const outputPath = process.argv[2] || 'build/fixture/syslog.db';
  createFixtureDb(outputPath);
  console.log(`Fixture database written to ${outputPath}`);
}
