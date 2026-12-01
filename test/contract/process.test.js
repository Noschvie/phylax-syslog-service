// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Contract Tests - Black-box testing of service process
 *
 * Tests the service by running it as a child process and communicating
 * over UDP and HTTP. Both Node.js and Go implementations should pass.
 *
 * Usage: set PHYLAX_SERVICE_COMMAND to the service binary
 *   - Node.js: npm run dev (or node src/index.js)
 *   - Go: ./service/phylax-syslog-service
 *
 * Run with: npm test -- test/contract/process.test.js
 */

import fs from 'fs';
import os from 'os';
import path from 'path';
import { startService } from '../helpers/service.js';

describe('Contract Tests - Service Process', () => {
  describe('File Rotation', () => {
    test('rotates file by size', async () => {
      const service = startService({
        env: {
          SYSLOG_FILE_SIZE_LIMIT: '1000', // Very small to force rotation
          SYSLOG_FLUSH_INTERVAL: '100',
        },
      });

      try {
        await service.waitFor('phylax-syslog-service started');

        // Send messages until rotation
        const longMessage = 'x'.repeat(500); // Each message ~550 bytes
        for (let i = 0; i < 5; i++) {
          await service.sendSyslog(`<14>Dec  1 12:00:00 rothost app: ${longMessage} ${i}`);
        }

        // Wait for rotation
        await new Promise((resolve) => setTimeout(resolve, 500));

        // Check for rotated file (hostname.YYYY-MM-DD.N.log)
        const files = fs.readdirSync(service.workDir);
        const rotatedFiles = files.filter((f) => /rothost\.\d{4}-\d{2}-\d{2}\.\d+\.log/.test(f));

        expect(rotatedFiles.length).toBeGreaterThan(0);
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('rotates at midnight', async () => {
      // Use PHYLAX_TEST_NOW_OFFSET to set fake time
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
    test('compresses rotated files', async () => {
      const service = startService({
        env: {
          SYSLOG_FILE_SIZE_LIMIT: '500',
          SYSLOG_FLUSH_INTERVAL: '100',
        },
      });

      try {
        await service.waitFor('phylax-syslog-service started');

        // Send enough data to trigger rotation and compression
        for (let i = 0; i < 10; i++) {
          await service.sendSyslog(`<14>Dec  1 12:00:00 ziphost app: Message ${i}`.padEnd(100));
        }

        // Wait for compression
        await new Promise((resolve) => setTimeout(resolve, 2000));

        // Check for ZIP file
        const files = fs.readdirSync(service.workDir);
        const zipFiles = files.filter((f) => f.endsWith('.log.zip'));

        expect(zipFiles.length).toBeGreaterThan(0);
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('ZIP contains original log file', async () => {
      // Send messages, create ZIP, extract and validate contents
      const service = startService({
        env: {
          SYSLOG_FILE_SIZE_LIMIT: '500',
        },
      });

      try {
        await service.waitFor('phylax-syslog-service started');

        for (let i = 0; i < 5; i++) {
          await service.sendSyslog(`<14>Dec  1 12:00:00 ziphost app: Msg ${i}`.padEnd(100));
        }

        await new Promise((resolve) => setTimeout(resolve, 2000));

        // TODO: Extract and validate ZIP contents
        // For now, just check that ZIP exists
        const files = fs.readdirSync(service.workDir);
        const zipFiles = files.filter((f) => f.endsWith('.log.zip'));

        expect(zipFiles.length).toBeGreaterThan(0);
      } finally {
        await service.cleanup();
      }
    }, 30000);
  });

  describe('Message Format - Standard', () => {
    test('output line format matches specification', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');

        // Send a test message
        await service.sendSyslog('<14>Dec  1 12:00:00 testhost app: Test message');

        await new Promise((resolve) => setTimeout(resolve, 500));

        // Read the output file
        const files = fs.readdirSync(service.workDir).filter((f) => f.endsWith('.log'));
        expect(files.length).toBeGreaterThan(0);

        const content = fs.readFileSync(path.join(service.workDir, files[0]), 'utf-8');

        // Format: YYYY-MM-DD HH:mm:ss.fff HOSTNAME [TAG] MESSAGE
        const lines = content.trim().split('\n');
        expect(lines.length).toBeGreaterThan(0);

        const line = lines[0];
        // Should contain timestamp, hostname, tag, message
        expect(line).toMatch(/\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}\.\d{3}/); // Timestamp
        expect(line).toContain('testhost'); // Hostname
        expect(line).toContain('[app]'); // Tag
        expect(line).toContain('Test message'); // Message
      } finally {
        await service.cleanup();
      }
    }, 30000);

    test('control characters are escaped', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');

        // Send message with tab and control character
        await service.sendSyslog('<14>Dec  1 12:00:00 escapehost app: Tab\there Bell\x07End');

        await new Promise((resolve) => setTimeout(resolve, 500));

        const files = fs.readdirSync(service.workDir).filter((f) => f.endsWith('.log'));
        const content = fs.readFileSync(path.join(service.workDir, files[0]), 'utf-8');

        // Tab should be preserved, bell should be escaped as #007
        expect(content).toContain('\t');
        expect(content).toContain('#007');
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
    test('GET /metrics returns Prometheus text format', async () => {
      const service = startService();

      try {
        await service.waitFor('phylax-syslog-service started');

        const { body: response } = await service.request('/metrics');

        // Should contain Prometheus format: HELP and TYPE lines
        expect(response).toContain('# HELP');
        expect(response).toContain('# TYPE');

        // Should have build info metric
        expect(response).toContain('phylax_syslog_build_info');
        expect(response).toContain('version=');
        expect(response).toContain('go=');

        // Should have process metrics
        expect(response).toContain('process_start_time_seconds');
        expect(response).toContain('process_resident_memory_bytes');

        // Should have runtime metrics
        expect(response).toContain('go_memstats_heap_inuse_bytes');
        expect(response).toContain('go_goroutines');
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
        expect(service.getOutput()).toContain('configuration');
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
});
