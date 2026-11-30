// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import os from 'os';
import path from 'path';
import {
  COMPRESSION_BACKLOG,
  OVERFLOW_ATTENTION_MS,
  STATUS,
  evaluateHealth,
} from '../src/health.js';

const now = 1_800_000_000_000;

describe('evaluateHealth', () => {
  let logDir;
  let config;
  let manager;

  beforeEach(() => {
    logDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-health-'));
    config = { syslogLogDir: logDir, syslogFlushInterval: 5000, syslogMaxLoggers: 10 };

    // Minimal stand-in with the state evaluateHealth reads
    const loggers = new Map([['host1', { lastWriteError: null }]]);
    manager = {
      syslogService: { getStatus: () => ({ isRunning: true, port: 514 }) },
      loggers,
      _allLoggers: () => Array.from(loggers.entries()),
      lastFlushAt: now - 1000,
      lastOverflowAt: null,
      logZipper: {
        getStatus: () => ({ queue: { queueSize: 0 } }),
        lastFailure: null,
        lastSuccessAt: null,
      },
      logRetention: { isEnabled: true, lastError: null, lastRunAt: now - 60000 },
    };
  });

  afterEach(() => {
    fs.rmSync(logDir, { recursive: true, force: true });
  });

  const evaluate = () => evaluateHealth({ manager, config, now });

  test('reports ok when everything works', () => {
    const health = evaluate();

    expect(health.status).toBe(STATUS.OK);
    expect(Object.keys(health.checks)).toEqual([
      'udp',
      'storage',
      'flush',
      'compression',
      'retention',
      'loggers',
      'database',
    ]);
    Object.values(health.checks).forEach((check) => expect(check.status).toBe(STATUS.OK));
    expect(health.version).toEqual(expect.any(String));
    expect(health.uptimeSeconds).toEqual(expect.any(Number));
  });

  test('fails while the service is starting', () => {
    expect(evaluateHealth({ manager: null, config, now }).status).toBe(STATUS.FAIL);
  });

  test('fails when the UDP socket is not listening', () => {
    manager.syslogService.getStatus = () => ({ isRunning: false, port: 514 });

    const health = evaluate();
    expect(health.status).toBe(STATUS.FAIL);
    expect(health.checks.udp.status).toBe(STATUS.FAIL);
  });

  test('fails when the log directory is not writable', () => {
    config.syslogLogDir = path.join(logDir, 'missing');

    const health = evaluate();
    expect(health.status).toBe(STATUS.FAIL);
    expect(health.checks.storage.message).toContain('not writable');
  });

  test('fails when a log file cannot be written', () => {
    manager.loggers.set('host2', { lastWriteError: { at: now, message: 'ENOSPC: no space left' } });

    const health = evaluate();
    expect(health.status).toBe(STATUS.FAIL);
    expect(health.checks.storage.message).toContain('host2: ENOSPC');
  });

  test('fails when no flush completed for three flush intervals', () => {
    manager.lastFlushAt = now - (3 * 5000 + 10000 + 1);

    const health = evaluate();
    expect(health.status).toBe(STATUS.FAIL);
    expect(health.checks.flush.status).toBe(STATUS.FAIL);
  });

  test('is ok before the first flush', () => {
    manager.lastFlushAt = null;

    expect(evaluate().checks.flush.status).toBe(STATUS.OK);
  });

  test('is degraded after a failed compression until the next success', () => {
    manager.logZipper.lastFailure = { at: now - 10, file: 'a.log', message: 'EIO' };
    expect(evaluate().status).toBe(STATUS.DEGRADED);
    expect(evaluate().checks.compression.message).toContain('a.log');

    manager.logZipper.lastSuccessAt = now;
    expect(evaluate().status).toBe(STATUS.OK);
  });

  test('is degraded with a compression backlog', () => {
    manager.logZipper.getStatus = () => ({ queue: { queueSize: COMPRESSION_BACKLOG + 1 } });

    expect(evaluate().checks.compression.status).toBe(STATUS.DEGRADED);
  });

  test('is degraded after a failed retention run, ok when retention is disabled', () => {
    manager.logRetention.lastError = { at: now, message: 'EACCES' };
    expect(evaluate().checks.retention.status).toBe(STATUS.DEGRADED);

    manager.logRetention.isEnabled = false;
    expect(evaluate().checks.retention.status).toBe(STATUS.OK);
  });

  test('is degraded for one hour after the logger limit was reached', () => {
    manager.lastOverflowAt = now - 1000;
    expect(evaluate().checks.loggers.status).toBe(STATUS.DEGRADED);

    manager.lastOverflowAt = now - OVERFLOW_ATTENTION_MS - 1;
    expect(evaluate().checks.loggers.status).toBe(STATUS.OK);
  });

  test('database check is ok when the database is disabled', () => {
    manager.databaseWriter = null;

    expect(evaluate().checks.database.status).toBe(STATUS.OK);
    expect(evaluate().checks.database.message).toContain('Disabled');
  });

  test('database check fails when the database is closed or cannot be written', () => {
    manager.databaseWriter = {
      isOpen: true,
      dbPath: '/data/syslog.db',
      lastWriteError: null,
      lastRetentionError: null,
      pending: [],
      getSizeBytes: () => 2 * 1024 * 1024,
    };
    expect(evaluate().checks.database).toEqual({
      status: STATUS.OK,
      message: '2.0 MB, 0 messages pending',
    });

    manager.databaseWriter.lastRetentionError = { at: now, message: 'busy' };
    expect(evaluate().checks.database.status).toBe(STATUS.DEGRADED);

    manager.databaseWriter.lastWriteError = { at: now, message: 'disk I/O error' };
    expect(evaluate().status).toBe(STATUS.FAIL);
    expect(evaluate().checks.database.message).toContain('disk I/O error');

    manager.databaseWriter.isOpen = false;
    expect(evaluate().checks.database.message).toContain('not open');
  });

  test('fail wins over degraded', () => {
    manager.lastOverflowAt = now;
    manager.syslogService.getStatus = () => ({ isRunning: false, port: 514 });

    expect(evaluate().status).toBe(STATUS.FAIL);
  });
});
