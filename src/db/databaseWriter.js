// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import path from 'path';
import { DatabaseSync } from 'node:sqlite';
import cron from 'node-cron';
import { getLogger } from '../utils/logger.js';
import { migrate, SCHEMA_VERSION } from './schema.js';
import {
  dbBatchDuration,
  dbPendingRows,
  dbRowsDeleted,
  dbRowsDropped,
  dbRowsWritten,
  dbSizeBytes,
  dbWriteErrors,
} from '../metrics.js';

const logger = getLogger('DatabaseWriter');

// Rows kept in memory while writes keep failing; beyond that the oldest are dropped
const MAX_PENDING_ROWS = 100000;

// Rows deleted per transaction by the retention
const RETENTION_BATCH_SIZE = 5000;

// Daily at 00:45 local time, after the file retention (00:30)
const DEFAULT_RETENTION_SCHEDULE = '45 0 * * *';

const DAY_MS = 24 * 60 * 60 * 1000;

const toMillis = (value) => (value instanceof Date ? value.getTime() : new Date(value).getTime());

/**
 * Writes received messages into the SQLite message store, in addition to the
 * log files. Single writer: only this class opens the database for writing.
 *
 * - Messages are buffered and written in one transaction per batch
 *   (SYSLOG_DB_FLUSH_INTERVAL), together with an upsert of the hosts table.
 * - On a write error the rows stay buffered and are retried with the next batch.
 * - Retention deletes messages older than SYSLOG_DB_RETENTION_DAYS in batches
 *   at startup and daily, then returns free pages (incremental vacuum).
 */
class DatabaseWriter {
  constructor(config, { retentionSchedule = DEFAULT_RETENTION_SCHEDULE } = {}) {
    this.config = config;
    this.dbPath = config.syslogDbPath;
    this.retentionSchedule = retentionSchedule;
    this.db = null;
    this.statements = null;
    this.pending = [];
    this.flushTimer = null;
    this.retentionTask = null;
    this.isCleaning = false;
    this.lastWriteAt = null;
    this.lastWriteError = null; // { at, message } of the last failed batch, null after a success
    this.lastRetentionRunAt = null;
    this.lastRetentionError = null;

    dbPendingRows.setCollector(() => this.pending.length);
    dbSizeBytes.setCollector(() => this.getSizeBytes());
  }

  get isOpen() {
    return this.db !== null;
  }

  /**
   * Open (and create or migrate) the database, start the batch timer and the retention
   */
  start() {
    fs.mkdirSync(path.dirname(this.dbPath), { recursive: true });

    this.db = new DatabaseSync(this.dbPath);
    // auto_vacuum only takes effect on an empty file, so before switching to WAL;
    // it is ignored for an existing database
    this.db.exec('PRAGMA auto_vacuum = INCREMENTAL');
    this.db.exec('PRAGMA journal_mode = WAL');
    this.db.exec('PRAGMA synchronous = NORMAL');
    this.db.exec('PRAGMA busy_timeout = 5000');
    const { from, to } = migrate(this.db);
    if (from !== to) {
      logger.info({ from, to }, from === 0 ? 'Database created' : 'Database schema migrated');
    }

    this.statements = {
      insertMessage: this.db.prepare(
        `INSERT INTO messages
           (received_at, timestamp, sender, hostname, facility, severity, tag, message, format, structured_data)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
      ),
      upsertHost: this.db.prepare(
        `INSERT INTO hosts (hostname, sender, first_seen, last_seen, message_count, last_severity)
         VALUES (?, ?, ?, ?, ?, ?)
         ON CONFLICT (hostname) DO UPDATE SET
           sender        = excluded.sender,
           last_seen     = max(last_seen, excluded.last_seen),
           message_count = message_count + excluded.message_count,
           last_severity = excluded.last_severity`,
      ),
      deleteBatch: this.db.prepare(
        `DELETE FROM messages WHERE id IN (
           SELECT id FROM messages WHERE received_at < ? ORDER BY id LIMIT ${RETENTION_BATCH_SIZE}
         )`,
      ),
    };

    this.flushTimer = setInterval(() => this.flush(), this.config.syslogDbFlushInterval);

    if (this.config.syslogDbRetentionDays > 0) {
      this.retentionTask = cron.schedule(this.retentionSchedule, () => this._runRetention(), {
        name: 'database-retention',
      });
      this._runRetention();
    }

    logger.info(
      {
        path: this.dbPath,
        schemaVersion: SCHEMA_VERSION,
        flushInterval: this.config.syslogDbFlushInterval,
        retentionDays: this.config.syslogDbRetentionDays,
      },
      'Database writer started',
    );
  }

  /**
   * Buffer a parsed message for the next batch
   * @param {import('../syslog/syslogMessage.js').default} message
   */
  add(message) {
    if (!this.isOpen) {
      return;
    }
    const receivedAt = toMillis(message.receptionTime);
    this.pending.push([
      receivedAt,
      message.timestamp ? toMillis(message.timestamp) : receivedAt,
      message.senderAddress ?? null,
      message.hostname || 'unknown',
      message.facility ?? null,
      message.level ?? null,
      message.tag ?? null,
      message.message ?? '',
      message.format || 'fallback',
      message.structuredData ?? null,
    ]);
  }

  /**
   * Write all buffered messages in one transaction. Synchronous; a batch of
   * 1,000 messages takes a few milliseconds.
   * @returns {number} rows written
   */
  flush() {
    if (!this.isOpen || this.pending.length === 0) {
      return 0;
    }

    const rows = this.pending;
    this.pending = [];
    const start = process.hrtime.bigint();

    try {
      this.db.exec('BEGIN IMMEDIATE');
      const hosts = new Map();
      for (const row of rows) {
        this.statements.insertMessage.run(...row);
        const [receivedAt, , sender, hostname, , severity] = row;
        const host = hosts.get(hostname);
        if (host) {
          host.sender = sender;
          host.lastSeen = Math.max(host.lastSeen, receivedAt);
          host.count += 1;
          host.lastSeverity = severity;
        } else {
          hosts.set(hostname, {
            sender,
            firstSeen: receivedAt,
            lastSeen: receivedAt,
            count: 1,
            lastSeverity: severity,
          });
        }
      }
      for (const [hostname, host] of hosts) {
        this.statements.upsertHost.run(
          hostname,
          host.sender,
          host.firstSeen,
          host.lastSeen,
          host.count,
          host.lastSeverity,
        );
      }
      this.db.exec('COMMIT');

      dbBatchDuration.observe(Number(process.hrtime.bigint() - start) / 1e9);
      dbRowsWritten.inc({}, rows.length);
      this.lastWriteAt = Date.now();
      this.lastWriteError = null;
      return rows.length;
    } catch (error) {
      try {
        this.db.exec('ROLLBACK');
      } catch {
        // No transaction open (BEGIN failed)
      }
      dbWriteErrors.inc();
      this.lastWriteError = { at: Date.now(), message: error.message };
      this._restoreRows(rows);
      logger.error({ err: error, rows: rows.length }, 'Failed to write messages to the database');
      return 0;
    }
  }

  /**
   * Delete messages received before the retention period, in batches
   * @param {number} now - reference time in ms (injectable for tests)
   * @returns {Promise<number>} deleted rows
   */
  async cleanup(now = Date.now()) {
    const days = this.config.syslogDbRetentionDays;
    if (!this.isOpen || !(days > 0)) {
      return 0;
    }

    const cutoff = now - days * DAY_MS;
    let deleted = 0;
    for (;;) {
      const { changes } = this.statements.deleteBatch.run(cutoff);
      deleted += Number(changes);
      if (changes < RETENTION_BATCH_SIZE) break;
      // Let the UDP socket and timers run between batches
      await new Promise((resolve) => setImmediate(resolve));
      if (!this.isOpen) return deleted;
    }

    if (deleted > 0) {
      this.db.exec('PRAGMA incremental_vacuum');
      dbRowsDeleted.inc({}, deleted);
      logger.info(
        { deleted, olderThan: new Date(cutoff).toISOString() },
        `Deleted ${deleted} expired messages from the database`,
      );
    }
    return deleted;
  }

  /**
   * Stop timers, write the remaining messages and close the database
   */
  stop() {
    if (this.flushTimer) {
      clearInterval(this.flushTimer);
      this.flushTimer = null;
    }
    if (this.retentionTask) {
      this.retentionTask.destroy();
      this.retentionTask = null;
    }
    if (!this.isOpen) {
      return;
    }

    this.flush();
    try {
      // Fold the WAL into the database file so it is complete on its own
      this.db.exec('PRAGMA wal_checkpoint(TRUNCATE)');
    } catch (error) {
      logger.warn({ err: error }, 'WAL checkpoint on close failed');
    }
    this.db.close();
    this.db = null;
    this.statements = null;
    logger.info('Database writer stopped');
  }

  /**
   * Size of the database including the WAL file, in bytes
   */
  getSizeBytes() {
    return ['', '-wal'].reduce((sum, suffix) => {
      try {
        return sum + fs.statSync(`${this.dbPath}${suffix}`).size;
      } catch {
        return sum;
      }
    }, 0);
  }

  getStatus() {
    return {
      path: this.dbPath,
      isOpen: this.isOpen,
      schemaVersion: SCHEMA_VERSION,
      pendingRows: this.pending.length,
      lastWriteAt: this.lastWriteAt,
      lastWriteError: this.lastWriteError,
      sizeBytes: this.getSizeBytes(),
    };
  }

  /**
   * Put rows of a failed batch back in front of newer ones, bounded
   */
  _restoreRows(rows) {
    let restored = rows.concat(this.pending);
    if (restored.length > MAX_PENDING_ROWS) {
      const dropped = restored.length - MAX_PENDING_ROWS;
      restored = restored.slice(dropped);
      dbRowsDropped.inc({}, dropped);
      logger.error(`Database buffer full, dropped ${dropped} oldest messages`);
    }
    this.pending = restored;
  }

  /**
   * Retention run without overlapping and without throwing
   */
  async _runRetention() {
    if (this.isCleaning) {
      return;
    }
    this.isCleaning = true;
    try {
      await this.cleanup();
      this.lastRetentionError = null;
    } catch (error) {
      this.lastRetentionError = { at: Date.now(), message: error.message };
      logger.error({ err: error }, 'Database retention failed');
    } finally {
      this.lastRetentionRunAt = Date.now();
      this.isCleaning = false;
    }
  }
}

export default DatabaseWriter;
