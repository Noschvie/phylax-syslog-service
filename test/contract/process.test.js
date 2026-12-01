// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Contract tests: black-box tests of the service process.
 *
 * Run the service binary as a child process and talk to it over UDP and
 * HTTP. They were written against the Node.js implementation (the reference
 * until the switch to Go) and passed with both.
 *
 * Run with: npm run test:contract (builds service/phylax-syslog-service first)
 */

import dgram from 'dgram';
import fs from 'fs';
import os from 'os';
import path from 'path';
import zlib from 'zlib';
import { startService } from '../helpers/service.js';

describe('Contract Tests - Service Process', () => {
  describe('File Rotation', () => {
    test('rotates file by size', async () => {
      const service = startService({
        env: {
          SYSLOG_FILE_SIZE_LIMIT: '1048577', // smallest allowed value: more than 1 MiB
          SYSLOG_FLUSH_INTERVAL: '100',
        },
      });

      try {
        await service.waitFor('phylax-syslog-service started');

        // 20 datagrams of about 60 KB exceed the limit
        const longMessage = 'x'.repeat(60000);
        for (let i = 0; i < 20; i++) {
          await service.sendSyslog(`<14>Dec  1 12:00:00 rothost app: ${longMessage} ${i}`);
          await new Promise((resolve) => setTimeout(resolve, 10));
        }

        // Wait for rotation (and possibly compression)
        let rotatedFiles = [];
        for (let i = 0; i < 50 && rotatedFiles.length === 0; i++) {
          await new Promise((resolve) => setTimeout(resolve, 100));
          rotatedFiles = fs
            .readdirSync(service.workDir)
            .filter((f) => /^rothost\.\d{4}-\d{2}-\d{2}(\.\d+)?\.log(\.zip)?$/.test(f));
        }
        expect(rotatedFiles.length).toBeGreaterThan(0);
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('rotates at midnight', async () => {
      // Fake clock of the Go service: PHYLAX_TEST_NOW_OFFSET and the file
      // .test-now-offset in its working directory (the Node.js service had none)
      const service = startService({
        env: {
          PHYLAX_TEST_NOW_OFFSET: '0',
        },
      });

      try {
        await service.waitFor('phylax-syslog-service started');

        // Send message at current time
        await service.sendSyslog('<14>Dec  1 12:00:00 midnighthost app: before midnight');

        await new Promise((resolve) => setTimeout(resolve, 100));

        // Advance time to next day by writing to .test-now-offset file
        const offsetFile = path.join(service.workDir, '.test-now-offset');
        fs.writeFileSync(offsetFile, String(24 * 60 * 60 * 1000)); // 24 hours in milliseconds

        // Send message after midnight
        await service.sendSyslog('<14>Dec  2 00:00:01 midnighthost app: after midnight');

        await new Promise((resolve) => setTimeout(resolve, 500));

        // Check for yesterday's rotated file (with optional sequence number)
        const files = fs.readdirSync(service.workDir);
        const yesterdaysFile = files.find((f) =>
          /midnighthost\.\d{4}-\d{2}-\d{2}(\.\d+)?\.log/.test(f),
        );

        expect(yesterdaysFile).toBeDefined();
      } finally {
        await service.cleanup();
      }
    }, 30000);
  });

  describe('ZIP Compression', () => {
    // Entries of a ZIP archive, read from its central directory
    const readZip = (file) => {
      const zip = fs.readFileSync(file);
      const eocd = zip.lastIndexOf(Buffer.from([0x50, 0x4b, 0x05, 0x06]));
      const count = zip.readUInt16LE(eocd + 10);
      let pos = zip.readUInt32LE(eocd + 16);
      const entries = {};
      for (let i = 0; i < count; i++) {
        const method = zip.readUInt16LE(pos + 10);
        const compressedSize = zip.readUInt32LE(pos + 20);
        const nameLength = zip.readUInt16LE(pos + 28);
        const extraLength = zip.readUInt16LE(pos + 30);
        const commentLength = zip.readUInt16LE(pos + 32);
        const localOffset = zip.readUInt32LE(pos + 42);
        const name = zip.toString('utf-8', pos + 46, pos + 46 + nameLength);
        const dataStart =
          localOffset +
          30 +
          zip.readUInt16LE(localOffset + 26) +
          zip.readUInt16LE(localOffset + 28);
        const data = zip.subarray(dataStart, dataStart + compressedSize);
        entries[name] = (method === 8 ? zlib.inflateRawSync(data) : data).toString('utf-8');
        pos += 46 + nameLength + extraLength + commentLength;
      }
      return entries;
    };

    test('compresses rotated files, the archive holds the rotated file', async () => {
      const service = startService({ env: { SYSLOG_FILE_SIZE_LIMIT: '1048577' } });

      try {
        await service.waitFor('phylax-syslog-service started');

        const longMessage = 'z'.repeat(60000);
        for (let i = 0; i < 20; i++) {
          await service.sendSyslog(`<14>Dec  1 12:00:00 ziphost app: ${i} ${longMessage}`);
          await new Promise((resolve) => setTimeout(resolve, 10));
        }

        let zipFiles = [];
        for (let i = 0; i < 100 && zipFiles.length === 0; i++) {
          await new Promise((resolve) => setTimeout(resolve, 100));
          zipFiles = fs
            .readdirSync(service.workDir)
            .filter((f) => /^ziphost\..*\.log\.zip$/.test(f));
        }
        expect(zipFiles.length).toBeGreaterThan(0);

        // One entry named like the rotated file; the rotated .log is gone
        const zipName = zipFiles[0];
        const logName = zipName.replace(/\.zip$/, '');
        const entries = readZip(path.join(service.workDir, zipName));
        expect(Object.keys(entries)).toEqual([logName]);
        expect(fs.existsSync(path.join(service.workDir, logName))).toBe(false);

        const lines = entries[logName].trimEnd().split('\n');
        expect(lines.length).toBeGreaterThan(0);
        lines.forEach((line, index) => {
          expect(line).toMatch(new RegExp(`ziphost \\[app\\] ${index} z{60000}$`));
        });
      } finally {
        await service.cleanup();
      }
    }, 30000);
  });

  describe('Message Format', () => {
    const readLog = (service, name) =>
      fs.readFileSync(path.join(service.workDir, name), 'utf-8').trimEnd().split('\n');

    const waitForLog = async (service, name) => {
      const file = path.join(service.workDir, name);
      for (let i = 0; i < 100 && !fs.existsSync(file); i += 1) {
        await new Promise((resolve) => setTimeout(resolve, 50));
      }
      await new Promise((resolve) => setTimeout(resolve, 300));
      return readLog(service, name);
    };

    test('standard: TIMESTAMP HOSTNAME [TAG] MESSAGE', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');
        await service.sendSyslog('<14>Dec  1 12:00:00 testhost app[42]: Test message');
        await service.sendSyslog('<14>Dec  1 12:00:01 testhost no tag here');

        const lines = await waitForLog(service, 'testhost.log');
        expect(lines).toEqual([
          expect.stringMatching(/^\d{4}-12-01 12:00:00\.000 testhost \[app\] Test message$/),
          expect.stringMatching(/^\d{4}-12-01 12:00:01\.000 testhost no tag here$/),
        ]);
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('extended: RECEPTION_TIME SENDER TIMESTAMP HOSTNAME [TAG] MESSAGE', async () => {
      const service = startService({ env: { SYSLOG_LOG_FORMAT: 'extended' } });

      try {
        await service.waitFor('phylax-syslog-service started');
        await service.sendSyslog('<14>Dec  1 12:00:00 exthost app: extended');

        const [line] = await waitForLog(service, 'exthost.log');
        expect(line).toMatch(
          /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3} 127\.0\.0\.1 \d{4}-12-01 12:00:00\.000 exthost \[app\] extended$/,
        );
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('control characters are escaped, every message stays on one line', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');
        await service.sendSyslog(
          '<14>Dec  1 12:00:00 escapehost app: Tab\there Bell\x07 Line1\nLine2\r\n',
        );

        const lines = await waitForLog(service, 'escapehost.log');
        expect(lines).toHaveLength(1);
        expect(lines[0]).toMatch(/\[app\] Tab\there Bell#007 Line1#012Line2$/);
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('unparsable messages are written under the sender address', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');
        await service.sendSyslog('plain text without syslog header');

        const [line] = await waitForLog(service, '127.0.0.1.log');
        expect(line).toMatch(
          /^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3} 127\.0\.0\.1 plain text without syslog header$/,
        );
      } finally {
        await service.cleanup();
      }
    }, 30000);
  });

  describe('Health Endpoint', () => {
    const CHECKS = ['udp', 'storage', 'flush', 'compression', 'retention', 'loggers', 'database'];

    test('GET /health returns the health report', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');

        const response = await service.request('/health');
        expect(response.status).toBe(200);
        expect(response.headers['content-type']).toBe('application/json; charset=utf-8');
        expect(response.headers['cache-control']).toBe('no-store');

        // Same shape as viewer/internal/service.Health
        const health = JSON.parse(response.body);
        expect(Object.keys(health).sort()).toEqual([
          'checks',
          'status',
          'uptimeSeconds',
          'version',
        ]);
        expect(health.status).toBe('ok');
        expect(typeof health.version).toBe('string');
        expect(typeof health.uptimeSeconds).toBe('number');
        expect(Object.keys(health.checks).sort()).toEqual([...CHECKS].sort());
        for (const name of CHECKS) {
          expect(health.checks[name]).toEqual({ status: 'ok', message: expect.any(String) });
        }
        expect(health.checks.database.message).toBe('Disabled (SYSLOG_DB_ENABLED=false)');
        expect(health.checks.udp.message).toBe(`Listening on UDP port ${service.env.SYSLOG_PORT}`);
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('GET /health reports the database when enabled', async () => {
      const service = startService({
        // Relative to the working directory of the child (its temporary log directory)
        env: {
          SYSLOG_DB_ENABLED: 'true',
          SYSLOG_DB_PATH: 'syslog.db',
          SYSLOG_DB_FLUSH_INTERVAL: '100',
        },
      });

      try {
        await service.waitFor('phylax-syslog-service started');
        await service.sendSyslog('<14>Dec  1 12:00:00 dbhost app: into the database');
        await new Promise((resolve) => setTimeout(resolve, 500));

        const health = JSON.parse((await service.request('/health')).body);
        expect(health.checks.database.status).toBe('ok');
        expect(health.checks.database.message).toMatch(/^\d+(\.\d)? (KB|MB), 0 messages pending$/);
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('GET /health returns 503 when the log directory is gone', async () => {
      // Separate log directory: the working directory of the child stays
      const logDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-health-'));
      const service = startService({ env: { SYSLOG_LOG_DIR: logDir } });

      try {
        await service.waitFor('phylax-syslog-service started');
        fs.rmSync(logDir, { recursive: true, force: true });

        const response = await service.request('/health');
        expect(response.status).toBe(503);
        const health = JSON.parse(response.body);
        expect(health.status).toBe('fail');
        expect(health.checks.storage.status).toBe('fail');
        expect(health.checks.storage.message).toContain(`Log directory ${logDir} is not writable`);
      } finally {
        await service.cleanup();
        fs.rmSync(logDir, { recursive: true, force: true });
      }
    }, 30000);

    test('HEAD has no body, other methods get 405, unknown paths 404', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');

        const head = await service.request('/health', 'HEAD');
        expect(head.status).toBe(200);
        expect(head.body).toBe('');

        const post = await service.request('/health', 'POST');
        expect(post.status).toBe(405);
        expect(post.headers.allow).toBe('GET, HEAD');

        expect((await service.request('/unknown')).status).toBe(404);
      } finally {
        await service.cleanup();
      }
    }, 30000);
  });

  describe('Metrics Endpoint', () => {
    // Every service metric with its type (docs/monitoring.md)
    const METRICS = {
      messages_received_total: 'counter',
      received_bytes_total: 'counter',
      message_errors_total: 'counter',
      socket_errors_total: 'counter',
      udp_receive_drops_total: 'counter',
      udp_receive_queue_bytes: 'gauge',
      udp_receive_buffer_bytes: 'gauge',
      lines_written_total: 'counter',
      write_errors_total: 'counter',
      lines_dropped_total: 'counter',
      write_duration_seconds: 'summary',
      buffered_lines: 'gauge',
      last_flush_timestamp_seconds: 'gauge',
      loggers_active: 'gauge',
      loggers_max: 'gauge',
      loggers_released_total: 'counter',
      overflow_messages_total: 'counter',
      rotations_total: 'counter',
      compressions_total: 'counter',
      compression_duration_seconds: 'summary',
      compression_queue_length: 'gauge',
      retention_runs_total: 'counter',
      retention_deleted_files_total: 'counter',
      db_rows_written_total: 'counter',
      db_write_errors_total: 'counter',
      db_rows_dropped_total: 'counter',
      db_rows_deleted_total: 'counter',
      db_batch_duration_seconds: 'summary',
      db_pending_rows: 'gauge',
      db_size_bytes: 'gauge',
      build_info: 'gauge',
    };

    // Value of a sample line, e.g. sample(body, 'phylax_syslog_loggers_max')
    const sample = (body, series) => {
      const line = body.split('\n').find((l) => l.startsWith(`${series} `));
      return line === undefined ? undefined : Number(line.slice(series.length + 1));
    };

    test('GET /metrics exports every metric with the same name and type', async () => {
      const service = startService({ env: { SYSLOG_MAX_LOGGERS: '42' } });

      try {
        await service.waitFor('phylax-syslog-service started');

        const response = await service.request('/metrics');
        expect(response.status).toBe(200);
        expect(response.headers['content-type']).toBe('text/plain; version=0.0.4; charset=utf-8');
        expect(response.headers['cache-control']).toBe('no-store');

        const body = response.body;
        for (const [name, type] of Object.entries(METRICS)) {
          expect(body).toContain(`# TYPE phylax_syslog_${name} ${type}\n`);
        }

        // Known label values are exported from the start
        for (const format of ['rfc5424', 'rfc3164', 'phylax', 'fallback']) {
          expect(sample(body, `phylax_syslog_messages_received_total{format="${format}"}`)).toBe(0);
        }
        for (const reason of ['daily', 'size']) {
          expect(sample(body, `phylax_syslog_rotations_total{reason="${reason}"}`)).toBe(0);
        }
        expect(body).toMatch(/^phylax_syslog_build_info\{.*version="[^"]+".*\} 1$/m);
        expect(sample(body, 'phylax_syslog_loggers_max')).toBe(42);
        expect(sample(body, 'process_start_time_seconds')).toBeGreaterThan(0);
        expect(sample(body, 'process_resident_memory_bytes')).toBeGreaterThan(0);
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('counters follow received and written messages', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');

        const rfc3164 = '<14>Dec  1 12:00:00 metrichost app: counted';
        const rfc5424 = '<13>1 2026-12-01T12:00:00.000Z metrichost app - - - counted too';
        await service.sendSyslog(rfc3164);
        await service.sendSyslog(rfc5424);
        await new Promise((resolve) => setTimeout(resolve, 500));

        const { body } = await service.request('/metrics');
        expect(sample(body, 'phylax_syslog_messages_received_total{format="rfc3164"}')).toBe(1);
        expect(sample(body, 'phylax_syslog_messages_received_total{format="rfc5424"}')).toBe(1);
        expect(sample(body, 'phylax_syslog_received_bytes_total')).toBe(
          Buffer.byteLength(rfc3164) + Buffer.byteLength(rfc5424),
        );
        expect(sample(body, 'phylax_syslog_lines_written_total')).toBe(2);
        expect(sample(body, 'phylax_syslog_loggers_active')).toBe(1);
        expect(sample(body, 'phylax_syslog_buffered_lines')).toBe(0);
        expect(sample(body, 'phylax_syslog_write_duration_seconds_count')).toBeGreaterThan(0);
        expect(sample(body, 'phylax_syslog_last_flush_timestamp_seconds')).toBeGreaterThan(
          Date.now() / 1000 - 10,
        );
        expect(sample(body, 'phylax_syslog_retention_runs_total{result="success"}')).toBe(1);
      } finally {
        await service.cleanup();
      }
    }, 30000);
  });

  describe('Shutdown', () => {
    test('graceful shutdown on SIGTERM', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');

        // Send a message
        await service.sendSyslog('<14>Dec  1 12:00:00 shutdownhost app: Before shutdown');

        // Wait for it to be processed
        await new Promise((resolve) => setTimeout(resolve, 300));

        // Send SIGTERM
        service.child.kill('SIGTERM');

        // Wait for shutdown
        const exitCode = await service.exited;

        expect(exitCode).toBe(0); // Should exit cleanly
        expect(service.getOutput()).toContain('shutdown');
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('buffered messages are written on shutdown', async () => {
      const service = startService({
        env: {
          SYSLOG_FLUSH_INTERVAL: '60000', // Long flush interval
        },
      });

      try {
        await service.waitFor('phylax-syslog-service started');

        // Send message that won't be flushed yet
        await service.sendSyslog('<14>Dec  1 12:00:00 bufferhost app: Buffered message');

        // Immediately shut down
        service.child.kill('SIGTERM');

        const exitCode = await service.exited;

        expect(exitCode).toBe(0);

        // Check that buffered message was written
        const files = fs.readdirSync(service.workDir).filter((f) => f.endsWith('.log'));
        const content = fs.readFileSync(path.join(service.workDir, files[0]), 'utf-8');

        expect(content).toContain('Buffered message');
      } finally {
        await service.cleanup();
      }
    }, 30000);
  });

  describe('Exit Codes', () => {
    test('exits with code 0 on SIGTERM', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');
        service.child.kill('SIGTERM');

        const code = await service.exited;
        expect(code).toBe(0);
      } finally {
        await service.cleanup();
      }
    }, 10000);

    test('exits with code 0 on SIGINT', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');
        service.child.kill('SIGINT');

        const code = await service.exited;
        expect(code).toBe(0);
      } finally {
        await service.cleanup();
      }
    }, 10000);

    test('exits with code 1 on configuration error', async () => {
      const service = startService({
        env: {
          SYSLOG_PORT: 'invalid',
        },
      });

      try {
        const code = await service.exited;
        expect(code).toBe(1);
        expect(service.getOutput()).toContain(
          'SYSLOG_PORT must be a valid port (1-65535), got: invalid',
        );
      } finally {
        await service.cleanup();
      }
    }, 10000);
  });

  describe('Logger Limits', () => {
    const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

    // Waits until the file exists and contains the text
    const waitForFile = async (file, text, timeoutMs = 5000) => {
      const start = Date.now();
      for (;;) {
        if (fs.existsSync(file) && fs.readFileSync(file, 'utf8').includes(text)) {
          return fs.readFileSync(file, 'utf8');
        }
        if (Date.now() - start > timeoutMs) {
          throw new Error(`Timeout waiting for "${text}" in ${file}`);
        }
        await sleep(50);
      }
    };

    test('writes new hosts to _overflow.log when SYSLOG_MAX_LOGGERS is reached', async () => {
      const service = startService({ env: { SYSLOG_MAX_LOGGERS: '2' } });

      try {
        await service.waitFor('phylax-syslog-service started');

        for (const host of ['limhost1', 'limhost2', 'limhost3', 'limhost4']) {
          await service.sendSyslog(`<14>Dec  1 12:00:00 ${host} app: message from ${host}`);
          await sleep(20);
        }

        const overflow = await waitForFile(
          path.join(service.workDir, '_overflow.log'),
          'message from limhost4',
        );
        expect(overflow).toContain('limhost3');
        expect(overflow).toContain('message from limhost3');
        expect(fs.existsSync(path.join(service.workDir, 'limhost1.log'))).toBe(true);
        expect(fs.existsSync(path.join(service.workDir, 'limhost2.log'))).toBe(true);
        expect(fs.existsSync(path.join(service.workDir, 'limhost3.log'))).toBe(false);
        expect(fs.existsSync(path.join(service.workDir, 'limhost4.log'))).toBe(false);

        // At most one warning per minute
        expect(service.getOutput().split('Logger limit reached').length - 1).toBe(1);
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('releases idle loggers and frees their slot', async () => {
      const service = startService({
        env: { SYSLOG_MAX_LOGGERS: '1', SYSLOG_LOGGER_IDLE_TIMEOUT: '300' },
      });

      try {
        await service.waitFor('phylax-syslog-service started');

        await service.sendSyslog('<14>Dec  1 12:00:00 idlehost app: first');
        await waitForFile(path.join(service.workDir, 'idlehost.log'), 'first');
        await service.waitFor('Released 1 idle loggers');

        // The slot is free again: the next host gets its own file
        await service.sendSyslog('<14>Dec  1 12:00:00 nexthost app: next');
        await waitForFile(path.join(service.workDir, 'nexthost.log'), 'next');
        expect(fs.existsSync(path.join(service.workDir, '_overflow.log'))).toBe(false);

        // After nexthost was released, idlehost reopens and appends to its file
        await sleep(800);
        await service.sendSyslog('<14>Dec  1 12:00:00 idlehost app: second');
        const content = await waitForFile(path.join(service.workDir, 'idlehost.log'), 'second');
        expect(content).toContain('first');
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('sanitizes the hostname used as file name', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');

        await service.sendSyslog('<14>Dec  1 12:00:00 bad/host app: sanitized');
        await waitForFile(path.join(service.workDir, 'bad_host.log'), 'sanitized');
        expect(fs.existsSync(path.join(service.workDir, 'bad'))).toBe(false);
      } finally {
        await service.cleanup();
      }
    }, 30000);
  });

  describe('Log Retention', () => {
    // YYYY-MM-DD in local time, daysAgo days before today
    const localDate = (daysAgo) => {
      const date = new Date();
      date.setDate(date.getDate() - daysAgo);
      const month = String(date.getMonth() + 1).padStart(2, '0');
      const day = String(date.getDate()).padStart(2, '0');
      return `${date.getFullYear()}-${month}-${day}`;
    };

    const prepareLogDir = (names) => {
      const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-retention-'));
      for (const name of names) {
        fs.writeFileSync(path.join(dir, name), 'x\n');
      }
      return dir;
    };

    test('deletes expired rotated files and archives at startup', async () => {
      const expired = [`rethost.${localDate(40)}.log`, `rethost.${localDate(31)}.1.log.zip`];
      const kept = [
        'rethost.log',
        `rethost.${localDate(30)}.log`,
        `rethost.${localDate(1)}.log.zip`,
      ];
      const logDir = prepareLogDir([...expired, ...kept]);
      const service = startService({
        env: { SYSLOG_LOG_DIR: logDir, SYSLOG_LOG_RETENTION_DAYS: '30' },
      });

      try {
        await service.waitFor('Deleted 2 expired log files');
        const files = fs.readdirSync(logDir);
        for (const name of expired) {
          expect(files).not.toContain(name);
        }
        for (const name of kept) {
          expect(files).toContain(name);
        }
      } finally {
        await service.cleanup();
        fs.rmSync(logDir, { recursive: true, force: true });
      }
    }, 30000);

    test('keeps everything with SYSLOG_LOG_RETENTION_DAYS=0', async () => {
      const name = `rethost.${localDate(400)}.log.zip`;
      const logDir = prepareLogDir([name]);
      const service = startService({
        env: { SYSLOG_LOG_DIR: logDir, SYSLOG_LOG_RETENTION_DAYS: '0' },
      });

      try {
        await service.waitFor('Log retention disabled');
        expect(fs.readdirSync(logDir)).toContain(name);
      } finally {
        await service.cleanup();
        fs.rmSync(logDir, { recursive: true, force: true });
      }
    }, 30000);
  });

  describe('Heartbeat', () => {
    // Collects the datagrams that arrive on a random local port
    const listenUdp = () =>
      new Promise((resolve) => {
        const socket = dgram.createSocket('udp4');
        const received = [];
        socket.on('message', (msg) => received.push(msg.toString()));
        socket.bind(0, '127.0.0.1', () =>
          resolve({ socket, received, port: socket.address().port }),
        );
      });

    const waitForCount = async (received, count, timeoutMs = 5000) => {
      const start = Date.now();
      while (received.length < count) {
        if (Date.now() - start > timeoutMs) {
          throw new Error(`Only ${received.length} of ${count} heartbeats received`);
        }
        await new Promise((resolve) => setTimeout(resolve, 20));
      }
    };

    test('sends heartbeats with an incrementing counter', async () => {
      const listener = await listenUdp();
      const service = startService({
        env: {
          HEARTBEAT_ENABLED: 'true',
          HEARTBEAT_DESTINATION: '127.0.0.1',
          HEARTBEAT_PORT: String(listener.port),
          HEARTBEAT_INTERVAL: '100',
        },
      });

      try {
        await waitForCount(listener.received, 3);
        listener.received.slice(0, 3).forEach((payload, index) => {
          const [kind, count, timestamp, name] = payload.split('|');
          expect(kind).toBe('HEARTBEAT');
          expect(count).toBe(String(index + 1));
          expect(timestamp).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/);
          expect(Math.abs(Date.parse(timestamp) - Date.now())).toBeLessThan(10000);
          expect(name).toBe('phylax-syslog-service');
        });
      } finally {
        await service.cleanup();
        listener.socket.close();
      }
    }, 30000);

    test('sends nothing when disabled', async () => {
      const listener = await listenUdp();
      const service = startService({
        env: {
          HEARTBEAT_DESTINATION: '127.0.0.1',
          HEARTBEAT_PORT: String(listener.port),
          HEARTBEAT_INTERVAL: '50',
        },
      });

      try {
        await service.waitFor('phylax-syslog-service started');
        await new Promise((resolve) => setTimeout(resolve, 300));
        expect(listener.received).toEqual([]);
      } finally {
        await service.cleanup();
        listener.socket.close();
      }
    }, 30000);
  });
});
