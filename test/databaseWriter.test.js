// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import { spawn } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { DatabaseSync } from 'node:sqlite';
import DatabaseWriter from '../src/db/databaseWriter.js';
import { APPLICATION_ID, SCHEMA_VERSION, migrate } from '../src/db/schema.js';
import SyslogMessage from '../src/syslog/syslogMessage.js';
import SyslogManager from '../src/syslog/syslogManager.js';

const DAY_MS = 24 * 60 * 60 * 1000;

const message = (raw, receptionTime = new Date(), sender = '192.168.1.10') =>
  new SyslogMessage(raw, receptionTime, sender);

describe('Database', () => {
  let dir;
  let dbPath;
  let writer;

  const createWriter = (overrides = {}) =>
    new DatabaseWriter({
      syslogDbPath: dbPath,
      syslogDbFlushInterval: 60000, // tests flush explicitly
      syslogDbRetentionDays: 0,
      ...overrides,
    });

  const read = (sql, ...params) => {
    const db = new DatabaseSync(dbPath, { readOnly: true });
    try {
      return db.prepare(sql).all(...params);
    } finally {
      db.close();
    }
  };

  beforeEach(() => {
    dir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-db-'));
    dbPath = path.join(dir, 'nested', 'syslog.db');
    writer = null;
  });

  afterEach(() => {
    if (writer) writer.stop();
    fs.rmSync(dir, { recursive: true, force: true });
  });

  describe('schema', () => {
    test('creates a new database with schema, identification and pragmas', () => {
      writer = createWriter();
      writer.start();

      const pragma = (name) => Object.values(read(`PRAGMA ${name}`)[0])[0];
      expect(pragma('application_id')).toBe(APPLICATION_ID);
      expect(pragma('user_version')).toBe(SCHEMA_VERSION);
      expect(pragma('journal_mode')).toBe('wal');
      expect(pragma('auto_vacuum')).toBe(2); // incremental
      const objects = read(
        `SELECT name FROM sqlite_schema WHERE type IN ('table','index','trigger')`,
      )
        .map((row) => row.name)
        .filter(
          (name) =>
            !name.startsWith('messages_fts_') ||
            name.endsWith('_insert') ||
            name.endsWith('_delete'),
        );
      expect(objects).toEqual(
        expect.arrayContaining([
          'messages',
          'messages_fts',
          'hosts',
          'messages_received_at',
          'messages_hostname_received_at',
          'messages_severity_received_at',
          'messages_fts_insert',
          'messages_fts_delete',
        ]),
      );
    });

    test('opens an existing database without migrating again', () => {
      writer = createWriter();
      writer.start();
      writer.add(message('<14>Nov 30 21:00:00 host1 app: kept'));
      writer.flush();
      writer.stop();

      writer = createWriter();
      writer.start();
      expect(read('SELECT count(*) AS c FROM messages')[0].c).toBe(1);
    });

    test('refuses a database of another application', () => {
      fs.mkdirSync(path.dirname(dbPath), { recursive: true });
      const other = new DatabaseSync(dbPath);
      other.exec('CREATE TABLE foreign_data (x)');
      other.close();

      const db = new DatabaseSync(dbPath);
      expect(() => migrate(db)).toThrow(/not a Phylax message store/);
      db.close();
    });

    test('refuses a database with a newer schema version', () => {
      fs.mkdirSync(path.dirname(dbPath), { recursive: true });
      const db = new DatabaseSync(dbPath);
      db.exec(
        `PRAGMA application_id = ${APPLICATION_ID}; PRAGMA user_version = ${SCHEMA_VERSION + 1}`,
      );

      expect(() => migrate(db)).toThrow(/newer than this service supports/);
      db.close();
    });
  });

  describe('writing', () => {
    test('stores all fields of parsed messages', () => {
      writer = createWriter();
      writer.start();
      const receivedAt = new Date('2026-12-01T10:00:00.123Z');
      writer.add(
        message(
          '<165>1 2026-12-01T10:59:59.500+01:00 router evntslog - ID47 [ex@1 a="b c"] link down',
          receivedAt,
          '10.0.0.1',
        ),
      );
      writer.add(message('not syslog at all', receivedAt, '10.0.0.2'));
      expect(writer.flush()).toBe(2);

      const rows = read('SELECT * FROM messages ORDER BY id');
      expect(rows[0]).toEqual({
        id: 1,
        received_at: receivedAt.getTime(),
        timestamp: Date.parse('2026-12-01T09:59:59.500Z'),
        sender: '10.0.0.1',
        hostname: 'router',
        facility: 20,
        severity: 5,
        tag: 'evntslog',
        message: 'link down',
        format: 'rfc5424',
        structured_data: '[ex@1 a="b c"]',
      });
      expect(rows[1]).toMatchObject({
        hostname: '10.0.0.2',
        timestamp: receivedAt.getTime(),
        tag: null,
        message: 'not syslog at all',
        format: 'fallback',
        structured_data: null,
      });
    });

    test('keeps line breaks in the stored message', () => {
      writer = createWriter();
      writer.start();
      writer.add(message('<14>Nov 30 21:00:00 host1 app: line1\nline2'));
      writer.flush();

      expect(read('SELECT message FROM messages')[0].message).toBe('line1\nline2');
    });

    test('maintains the hosts table across batches', () => {
      writer = createWriter();
      writer.start();
      const t = (minutes) => new Date(Date.UTC(2026, 11, 1, 10, minutes));
      writer.add(message('<14>Nov 30 21:00:00 host1 app: a', t(0), '10.0.0.1'));
      writer.add(message('<11>Nov 30 21:00:00 host1 app: b', t(5), '10.0.0.9'));
      writer.add(message('<14>Nov 30 21:00:00 host2 app: c', t(1)));
      writer.flush();
      writer.add(message('<12>Nov 30 21:00:00 host1 app: d', t(10), '10.0.0.9'));
      writer.flush();

      expect(read('SELECT * FROM hosts ORDER BY hostname')).toEqual([
        {
          hostname: 'host1',
          sender: '10.0.0.9',
          first_seen: t(0).getTime(),
          last_seen: t(10).getTime(),
          message_count: 3,
          last_severity: 4,
        },
        expect.objectContaining({ hostname: 'host2', message_count: 1 }),
      ]);
    });

    test('indexes messages for word and prefix search', () => {
      writer = createWriter();
      writer.start();
      writer.add(message('<14>Nov 30 21:00:00 tasmota-9FBF00 tasmota: MQT: link down'));
      writer.add(message('<14>Nov 30 21:00:00 nas smartd: all fine'));
      writer.flush();

      const search = (query) =>
        read(
          'SELECT m.hostname FROM messages_fts f JOIN messages m ON m.id = f.rowid WHERE messages_fts MATCH ?',
          query,
        ).map((row) => row.hostname);
      expect(search('"9FBF"* AND "link"*')).toEqual(['tasmota-9FBF00']);
      expect(search('"smart"*')).toEqual(['nas']);
      expect(search('"FBF"*')).toEqual([]); // no substring search inside words
    });

    test('keeps rows after a failed batch and writes them with the next one', () => {
      writer = createWriter();
      writer.start();
      writer.add(message('<14>Nov 30 21:00:00 host1 app: first'));
      const { insertMessage } = writer.statements;
      writer.statements.insertMessage = {
        run: () => {
          throw new Error('disk I/O error');
        },
      };

      expect(writer.flush()).toBe(0);
      expect(writer.lastWriteError.message).toBe('disk I/O error');
      expect(writer.pending).toHaveLength(1);

      writer.statements.insertMessage = insertMessage;
      writer.add(message('<14>Nov 30 21:00:00 host1 app: second'));
      expect(writer.flush()).toBe(2);
      expect(writer.lastWriteError).toBeNull();
      expect(read('SELECT message FROM messages ORDER BY id').map((r) => r.message)).toEqual([
        'first',
        'second',
      ]);
    });

    test('ignores messages after stop and writes pending ones on stop', () => {
      writer = createWriter();
      writer.start();
      writer.add(message('<14>Nov 30 21:00:00 host1 app: pending'));
      writer.stop();
      writer.add(message('<14>Nov 30 21:00:00 host1 app: after stop'));

      expect(read('SELECT message FROM messages').map((r) => r.message)).toEqual(['pending']);
      expect(fs.existsSync(`${dbPath}-wal`) ? fs.statSync(`${dbPath}-wal`).size : 0).toBe(0);
      writer = null;
    });

    test('writes batches on its own timer', async () => {
      writer = createWriter({ syslogDbFlushInterval: 50 });
      writer.start();
      writer.add(message('<14>Nov 30 21:00:00 host1 app: timed'));

      await new Promise((resolve) => setTimeout(resolve, 200));
      expect(read('SELECT count(*) AS c FROM messages')[0].c).toBe(1);
    });
  });

  describe('retention', () => {
    test('deletes messages older than the retention period in batches', async () => {
      writer = createWriter({ syslogDbRetentionDays: 14 });
      const now = Date.UTC(2026, 11, 1, 12);
      writer.start();
      for (let i = 0; i < 12000; i += 1) {
        writer.add(message(`<14>Nov 1 21:00:00 old app: ${i}`, new Date(now - 20 * DAY_MS)));
      }
      writer.add(message('<14>Nov 17 21:00:00 edge app: kept', new Date(now - 14 * DAY_MS + 1000)));
      writer.add(message('<14>Dec 1 11:00:00 new app: kept', new Date(now - 1000)));
      writer.flush();

      expect(await writer.cleanup(now)).toBe(12000);
      expect(read('SELECT hostname FROM messages ORDER BY id').map((r) => r.hostname)).toEqual([
        'edge',
        'new',
      ]);
      // The full-text index follows the deletions
      expect(
        read(`SELECT count(*) AS c FROM messages_fts WHERE messages_fts MATCH '"old"*'`)[0].c,
      ).toBe(0);
      // Hosts keep their history
      expect(read(`SELECT message_count FROM hosts WHERE hostname = 'old'`)[0].message_count).toBe(
        12000,
      );
    });

    test('keeps everything with a retention of 0', async () => {
      writer = createWriter({ syslogDbRetentionDays: 0 });
      writer.start();
      writer.add(message('<14>Nov 30 21:00:00 host1 app: ancient', new Date(0)));
      writer.flush();

      expect(await writer.cleanup()).toBe(0);
      expect(read('SELECT count(*) AS c FROM messages')[0].c).toBe(1);
    });
  });

  test('a reader in another process can read while the service writes', async () => {
    writer = createWriter();
    writer.start();
    writer.add(message('<14>Nov 30 21:00:00 host1 app: initial'));
    writer.flush();

    // Read-only reader in a separate Node.js process, as the viewer container will do
    const readerScript = `
      import { DatabaseSync } from 'node:sqlite';
      const counts = [];
      for (let i = 0; i < 20; i += 1) {
        const db = new DatabaseSync(process.argv[1], { readOnly: true });
        db.exec('PRAGMA busy_timeout = 5000');
        counts.push(db.prepare('SELECT count(*) AS c FROM messages').get().c);
        db.close();
        await new Promise((resolve) => setTimeout(resolve, 25));
      }
      console.log(JSON.stringify(counts));
    `;
    const env = { ...process.env };
    delete env.NODE_OPTIONS;
    const reader = spawn(
      process.execPath,
      ['--no-warnings', '--input-type=module', '-e', readerScript, dbPath],
      { env },
    );
    let output = '';
    let errors = '';
    reader.stdout.on('data', (chunk) => {
      output += chunk;
    });
    reader.stderr.on('data', (chunk) => {
      errors += chunk;
    });
    const exited = new Promise((resolve) => reader.on('exit', resolve));

    const writing = setInterval(() => {
      for (let i = 0; i < 100; i += 1) writer.add(message(`<14>Nov 30 21:00:00 host1 app: ${i}`));
      writer.flush();
    }, 20);
    const code = await exited;
    clearInterval(writing);

    expect(errors).toBe('');
    expect(code).toBe(0);
    const counts = JSON.parse(output);
    expect(counts[0]).toBeGreaterThanOrEqual(1);
    expect(counts[counts.length - 1]).toBeGreaterThan(counts[0]);
    counts.slice(1).forEach((count, i) => expect(count).toBeGreaterThanOrEqual(counts[i]));
  });

  test('SyslogManager writes received messages to the database when enabled', async () => {
    const manager = new SyslogManager({
      syslogLogDir: dir,
      syslogPort: 5514,
      syslogFileSizeLimit: 10 * 1024 * 1024,
      syslogLogFormat: 'standard',
      syslogLogRetentionDays: 0,
      syslogMaxLoggers: 10,
      syslogLoggerIdleTimeout: 0,
      syslogDbEnabled: true,
      syslogDbPath: dbPath,
      syslogDbFlushInterval: 60000,
      syslogDbRetentionDays: 0,
    });
    manager.databaseWriter.start();
    manager._onSyslogMessage(message('<14>Nov 30 21:00:00 host1 app: via manager'));
    manager.databaseWriter.flush();

    expect(read('SELECT message FROM messages')[0].message).toBe('via manager');
    expect(manager.getStatus().database).toMatchObject({
      isOpen: true,
      schemaVersion: SCHEMA_VERSION,
    });
    manager.databaseWriter.stop();
    await manager.logZipper.stop();
  });
});
