// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import path from 'path';
import cron from 'node-cron';
import { getLogger } from '../utils/logger.js';
import { retentionDeletedFiles, retentionRuns } from '../metrics.js';

const logger = getLogger('LogRetention');

// Daily at 00:30 local time, after the midnight rotation
const DEFAULT_SCHEDULE = '30 0 * * *';

// Rotated files: <host>.<YYYY-MM-DD>[.<n>].log and their .zip archives.
// The active file <host>.log has no date and never matches.
const ROTATED_FILE_PATTERN = /\.(\d{4}-\d{2}-\d{2})(?:\.\d+)?\.log(?:\.zip)?$/;

/**
 * Deletes rotated log files and archives older than SYSLOG_LOG_RETENTION_DAYS.
 * The age is taken from the date in the file name (the day the messages were
 * received), not from the file's modification time.
 */
class LogRetention {
  constructor(config, { schedule = DEFAULT_SCHEDULE } = {}) {
    this.config = config;
    this.schedule = schedule;
    this.task = null;
    this.isRunning = false;
    this.lastRunAt = null;
    this.lastError = null; // { at, message } of the last failed run, null after a success
  }

  get isEnabled() {
    return this.config.syslogLogRetentionDays > 0;
  }

  /**
   * Run one cleanup now and schedule it daily
   */
  start() {
    if (!this.isEnabled) {
      logger.info('Log retention disabled (SYSLOG_LOG_RETENTION_DAYS=0)');
      return;
    }

    this.task = cron.schedule(this.schedule, () => this._runSafely(), { name: 'log-retention' });
    logger.info(
      { retentionDays: this.config.syslogLogRetentionDays, schedule: this.schedule },
      'Log retention started',
    );

    this._runSafely();
  }

  /**
   * Stop the scheduled cleanup
   */
  stop() {
    if (this.task) {
      this.task.destroy();
      this.task = null;
      logger.info('Log retention stopped');
    }
  }

  /**
   * Delete rotated files whose date is older than the retention period.
   * @param {Date} now - Reference time (injectable for tests)
   * @returns {Promise<string[]>} Deleted file names
   */
  async cleanup(now = new Date()) {
    if (!this.isEnabled) {
      return [];
    }

    const cutoffDate = this._getCutoffDate(now);
    const entries = await fs.promises.readdir(this.config.syslogLogDir, { withFileTypes: true });
    const deleted = [];

    for (const entry of entries) {
      const match = entry.isFile() && entry.name.match(ROTATED_FILE_PATTERN);
      if (!match || match[1] >= cutoffDate) {
        continue;
      }

      try {
        await fs.promises.unlink(path.join(this.config.syslogLogDir, entry.name));
        deleted.push(entry.name);
      } catch (error) {
        logger.warn({ err: error }, `Failed to delete expired file: ${entry.name}`);
      }
    }

    if (deleted.length > 0) {
      logger.info(
        { count: deleted.length, olderThan: cutoffDate },
        `Deleted ${deleted.length} expired log files`,
      );
    } else {
      logger.debug({ olderThan: cutoffDate }, 'No expired log files');
    }

    return deleted;
  }

  /**
   * Oldest date (YYYY-MM-DD, local time) that is still kept
   */
  _getCutoffDate(now) {
    const cutoff = new Date(now);
    cutoff.setDate(cutoff.getDate() - this.config.syslogLogRetentionDays);
    const year = cutoff.getFullYear();
    const month = String(cutoff.getMonth() + 1).padStart(2, '0');
    const day = String(cutoff.getDate()).padStart(2, '0');
    return `${year}-${month}-${day}`;
  }

  /**
   * Run a cleanup without overlapping runs and without throwing
   */
  async _runSafely() {
    if (this.isRunning) {
      return;
    }
    this.isRunning = true;
    try {
      const deleted = await this.cleanup();
      retentionRuns.inc({ result: 'success' });
      retentionDeletedFiles.inc({}, deleted.length);
      this.lastError = null;
    } catch (error) {
      retentionRuns.inc({ result: 'failure' });
      this.lastError = { at: Date.now(), message: error.message };
      logger.error({ err: error }, 'Log retention cleanup failed');
    } finally {
      this.lastRunAt = Date.now();
      this.isRunning = false;
    }
  }
}

export default LogRetention;
