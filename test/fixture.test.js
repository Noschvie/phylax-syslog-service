// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import os from 'os';
import path from 'path';
import { DatabaseSync } from 'node:sqlite';
import { FIXTURE_SUMMARY, createFixtureDb } from '../scripts/create-fixture-db.js';
import { APPLICATION_ID, SCHEMA_VERSION } from '../src/db/schema.js';

// The contract fixture for the Phylax Syslog Viewer must be complete and identical on every run

describe('Contract fixture database', () => {
  let dir;

  beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-fixture-'));
  });

  afterEach(() => {
    fs.rmSync(dir, { recursive: true, force: true });
  });

  const dump = (dbPath) => {
    const db = new DatabaseSync(dbPath, { readOnly: true });
    try {
      return {
        applicationId: db.prepare('PRAGMA application_id').get().application_id,
        schemaVersion: db.prepare('PRAGMA user_version').get().user_version,
        messages: db.prepare('SELECT * FROM messages ORDER BY id').all(),
        hosts: db.prepare('SELECT * FROM hosts ORDER BY hostname').all(),
        formats: Object.fromEntries(
          db
            .prepare('SELECT format, count(*) AS c FROM messages GROUP BY format')
            .all()
            .map((row) => [row.format, row.c]),
        ),
      };
    } finally {
      db.close();
    }
  };

  test('contains the documented messages, hosts and formats', () => {
    const dbPath = path.join(dir, 'syslog.db');
    createFixtureDb(dbPath);
    const content = dump(dbPath);

    expect(content.applicationId).toBe(APPLICATION_ID);
    expect(content.schemaVersion).toBe(SCHEMA_VERSION);
    expect(content.messages).toHaveLength(FIXTURE_SUMMARY.messages);
    expect(content.hosts).toHaveLength(FIXTURE_SUMMARY.hosts);
    expect(content.formats).toEqual(FIXTURE_SUMMARY.formats);
    // ids follow reception time
    const times = content.messages.map((row) => row.received_at);
    expect(times).toEqual([...times].sort((a, b) => a - b));
  });

  test('is identical on every run and independent of the local time zone', () => {
    const first = path.join(dir, 'first.db');
    const second = path.join(dir, 'second.db');
    const previousTz = process.env.TZ;
    try {
      process.env.TZ = 'Europe/Vienna';
      createFixtureDb(first);
      process.env.TZ = 'America/New_York';
      createFixtureDb(second);
    } finally {
      if (previousTz === undefined) delete process.env.TZ;
      else process.env.TZ = previousTz;
    }

    expect(dump(second)).toEqual(dump(first));
    expect(process.env.TZ).toBe(previousTz);
  });
});
