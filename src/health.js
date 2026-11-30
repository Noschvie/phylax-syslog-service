// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import { appVersion } from './utils/version.js';

/**
 * Health evaluation for GET /health.
 *
 * Every check reports "ok", "degraded" or "fail". The overall status is the
 * worst of them. Only "fail" makes the endpoint answer 503 (container
 * unhealthy): the service cannot receive or store messages. "degraded" means
 * it still works, but needs attention.
 */

export const STATUS = { OK: 'ok', DEGRADED: 'degraded', FAIL: 'fail' };

// Compression queue length that is considered a backlog
export const COMPRESSION_BACKLOG = 50;

// How long an overflow keeps the logger check degraded
export const OVERFLOW_ATTENTION_MS = 60 * 60 * 1000;

const ok = (message) => ({ status: STATUS.OK, message });
const degraded = (message) => ({ status: STATUS.DEGRADED, message });
const fail = (message) => ({ status: STATUS.FAIL, message });

const RANK = { [STATUS.OK]: 0, [STATUS.DEGRADED]: 1, [STATUS.FAIL]: 2 };

const checkUdp = (manager) => {
  const { isRunning, port } = manager.syslogService.getStatus();
  return isRunning ? ok(`Listening on UDP port ${port}`) : fail('UDP socket is not listening');
};

const checkStorage = (manager, config) => {
  try {
    fs.accessSync(config.syslogLogDir, fs.constants.W_OK);
  } catch (error) {
    return fail(`Log directory ${config.syslogLogDir} is not writable: ${error.message}`);
  }

  const failing = manager._allLoggers().filter(([, syslogLogger]) => syslogLogger.lastWriteError);
  if (failing.length > 0) {
    const [name, syslogLogger] = failing[0];
    return fail(
      `${failing.length} log file(s) cannot be written, e.g. ${name}: ${syslogLogger.lastWriteError.message}`,
    );
  }
  return ok(`Log directory ${config.syslogLogDir} is writable`);
};

const checkFlush = (manager, config, now) => {
  // A flush that does not finish (e.g. hanging storage) or a stopped timer
  const maxAgeMs = 3 * config.syslogFlushInterval + 10000;
  if (!manager.lastFlushAt) {
    return ok('Waiting for the first flush');
  }
  const ageMs = now - manager.lastFlushAt;
  if (ageMs > maxAgeMs) {
    return fail(`No completed flush for ${Math.round(ageMs / 1000)} s`);
  }
  return ok(`Last flush ${Math.round(ageMs / 1000)} s ago`);
};

const checkCompression = (manager) => {
  const zipper = manager.logZipper;
  const { queueSize } = zipper.getStatus().queue;
  const { lastFailure, lastSuccessAt } = zipper;
  if (lastFailure && (!lastSuccessAt || lastFailure.at > lastSuccessAt)) {
    return degraded(`Last compression failed (${lastFailure.file}): ${lastFailure.message}`);
  }
  if (queueSize > COMPRESSION_BACKLOG) {
    return degraded(`${queueSize} files waiting for compression`);
  }
  return ok(`${queueSize} files waiting for compression`);
};

const checkRetention = (manager) => {
  const retention = manager.logRetention;
  if (!retention.isEnabled) {
    return ok('Disabled (SYSLOG_LOG_RETENTION_DAYS=0)');
  }
  if (retention.lastError) {
    return degraded(`Last cleanup failed: ${retention.lastError.message}`);
  }
  return ok(
    retention.lastRunAt
      ? `Last cleanup ${new Date(retention.lastRunAt).toISOString()}`
      : 'First cleanup pending',
  );
};

const formatBytes = (bytes) =>
  bytes >= 1024 * 1024
    ? `${(bytes / 1024 / 1024).toFixed(1)} MB`
    : `${Math.round(bytes / 1024)} KB`;

const checkDatabase = (manager) => {
  const writer = manager.databaseWriter;
  if (!writer) {
    return ok('Disabled (SYSLOG_DB_ENABLED=false)');
  }
  if (!writer.isOpen) {
    return fail(`Database ${writer.dbPath} is not open`);
  }
  if (writer.lastWriteError) {
    return fail(`Writing to the database fails: ${writer.lastWriteError.message}`);
  }
  if (writer.lastRetentionError) {
    return degraded(`Last database cleanup failed: ${writer.lastRetentionError.message}`);
  }
  return ok(`${formatBytes(writer.getSizeBytes())}, ${writer.pending.length} messages pending`);
};

const checkLoggers = (manager, config, now) => {
  const active = manager.loggers.size;
  const max = config.syslogMaxLoggers;
  if (manager.lastOverflowAt && now - manager.lastOverflowAt < OVERFLOW_ATTENTION_MS) {
    return degraded(
      `Logger limit reached (${active}/${max}), new hosts are written to _overflow.log`,
    );
  }
  return ok(`${active}/${max} loggers active`);
};

/**
 * @returns {{ status: string, version: string, uptimeSeconds: number, checks: object }}
 */
export function evaluateHealth({ manager, config, now = Date.now() }) {
  if (!manager) {
    return {
      status: STATUS.FAIL,
      version: appVersion,
      uptimeSeconds: Math.round(process.uptime()),
      checks: { startup: fail('Service is starting') },
    };
  }

  const checks = {
    udp: checkUdp(manager),
    storage: checkStorage(manager, config),
    flush: checkFlush(manager, config, now),
    compression: checkCompression(manager),
    retention: checkRetention(manager),
    loggers: checkLoggers(manager, config, now),
    database: checkDatabase(manager),
  };

  const status = Object.values(checks).reduce(
    (worst, check) => (RANK[check.status] > RANK[worst] ? check.status : worst),
    STATUS.OK,
  );

  return {
    status,
    version: appVersion,
    uptimeSeconds: Math.round(process.uptime()),
    checks,
  };
}
