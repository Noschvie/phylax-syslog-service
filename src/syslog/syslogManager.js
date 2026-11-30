// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import { getLogger } from '../utils/logger.js';
import SyslogService from './syslogService.js';
import SyslogLogger from './syslogLogger.js';
import LogZipper from './logZipper.js';
import LogRetention from './logRetention.js';
import DatabaseWriter from '../db/databaseWriter.js';
import {
  bufferedLines,
  compressionQueueLength,
  lastFlushTimestamp,
  loggersActive,
  loggersMax,
  loggersReleased,
  overflowMessages,
} from '../metrics.js';

const logger = getLogger('SyslogManager');

// Shared logger for hosts that arrive while the logger limit is reached
export const OVERFLOW_LOGGER_NAME = '_overflow';

// Minimum time between two "logger limit reached" warnings
const OVERFLOW_WARNING_INTERVAL_MS = 60000;

/**
 * Manages all syslog components
 * Coordinates SyslogService, SyslogLoggers, and LogZipper
 */
class SyslogManager {
  constructor(config) {
    this.config = config;
    this.syslogService = new SyslogService(config, (message) => this._onSyslogMessage(message));
    this.loggers = new Map(); // sanitized hostname -> SyslogLogger
    this.overflowLogger = null; // created when SYSLOG_MAX_LOGGERS is reached
    this.overflowMessages = 0; // messages routed to the overflow logger since the last warning
    this.overflowMessagesTotal = 0;
    this.lastOverflowWarningAt = 0;
    this.lastOverflowAt = null; // time of the last message routed to the overflow logger
    this.lastFlushAt = null; // time of the last completed periodic flush
    this.logZipper = new LogZipper(config);
    this.logRetention = new LogRetention(config);
    this.databaseWriter = config.syslogDbEnabled ? new DatabaseWriter(config) : null;
    this.isStopped = false;

    // Current state for GET /metrics
    loggersActive.setCollector(() => this.loggers.size);
    loggersMax.setCollector(() => this.config.syslogMaxLoggers);
    bufferedLines.setCollector(() =>
      this._allLoggers().reduce((sum, [, syslogLogger]) => sum + syslogLogger.buffer.length, 0),
    );
    compressionQueueLength.setCollector(() => this.logZipper.getStatus().queue.queueSize);
    lastFlushTimestamp.setCollector(() => (this.lastFlushAt ? this.lastFlushAt / 1000 : 0));
  }

  /**
   * Start the manager and all services
   */
  async start() {
    try {
      logger.info('Starting Syslog Manager');

      // Reset stopped flag on start
      this.isStopped = false;

      // Start work queue (used by zipper)
      this.logZipper.start();
      logger.info('Log zipper started');

      // Delete expired rotated files now and daily
      this.logRetention.start();

      // Open the message database before the first message can arrive
      if (this.databaseWriter) {
        this.databaseWriter.start();
      }

      // Start syslog service
      await this.syslogService.start();
      logger.info('Syslog service started');

      logger.info('Syslog Manager fully started');
    } catch (error) {
      logger.error({ err: error }, 'Failed to start Syslog Manager');
      throw error;
    }
  }

  /**
   * Stop the manager and all services gracefully
   * Safe to call multiple times (idempotent)
   */
  async stop() {
    // Prevent multiple simultaneous stops
    if (this.isStopped) {
      logger.debug('Stop already in progress or completed');
      return;
    }
    this.isStopped = true;

    try {
      logger.info('Stopping Syslog Manager');

      // Stop receiving new messages
      await this.syslogService.stop();
      logger.info('Syslog service stopped');

      // Flush all loggers
      await this._flushAllLoggers();
      logger.info('All loggers flushed');

      // Write the last messages to the database and close it
      if (this.databaseWriter) {
        this.databaseWriter.stop();
      }

      // Stop scheduled cleanup and compression queue
      this.logRetention.stop();
      await this.logZipper.stop();
      logger.info('Log zipper stopped');

      // Clear all loggers
      this.loggers.clear();
      this.overflowLogger = null;
      logger.info('All loggers cleared');

      logger.info('Syslog Manager fully stopped');
    } catch (error) {
      logger.error({ err: error }, 'Error stopping Syslog Manager');
    }
  }

  /**
   * Get manager status
   */
  getStatus() {
    return {
      syslogService: this.syslogService.getStatus(),
      loggers: Array.from(this.loggers.values()).map((syslogLogger) => syslogLogger.getStatus()),
      loggerLimit: {
        active: this.loggers.size,
        max: this.config.syslogMaxLoggers,
        overflowMessages: this.overflowMessagesTotal,
      },
      logZipper: this.logZipper.getStatus(),
      database: this.databaseWriter ? this.databaseWriter.getStatus() : null,
    };
  }

  /**
   * Handle incoming syslog message
   */
  _onSyslogMessage(message) {
    try {
      // Get or create logger for this hostname. The key is the sanitized name,
      // i.e. the file name, so two hostnames never write to the same file
      // through different loggers.
      const loggerKey = SyslogLogger.sanitizeName(message.hostname || 'unknown');
      const syslogLogger = this.loggers.get(loggerKey) || this._createLogger(loggerKey);

      // Log the message
      syslogLogger.log(message);
      if (this.databaseWriter) {
        this.databaseWriter.add(message);
      }

      logger.debug(
        {
          facility: message.facilityName,
          level: message.levelName,
        },
        `Message logged to ${loggerKey}`,
      );
    } catch (error) {
      logger.error({ err: error }, 'Error handling syslog message');
    }
  }

  /**
   * Create a logger for a new host, or return the shared overflow logger when
   * SYSLOG_MAX_LOGGERS is reached
   */
  _createLogger(loggerKey) {
    if (this.loggers.size >= this.config.syslogMaxLoggers) {
      return this._getOverflowLogger(loggerKey);
    }

    const syslogLogger = this._newSyslogLogger(loggerKey);
    this.loggers.set(loggerKey, syslogLogger);
    logger.info(`Created logger for: ${loggerKey}`);
    return syslogLogger;
  }

  _getOverflowLogger(loggerKey) {
    if (!this.overflowLogger) {
      this.overflowLogger = this._newSyslogLogger(OVERFLOW_LOGGER_NAME);
    }

    this.overflowMessages += 1;
    this.overflowMessagesTotal += 1;
    overflowMessages.inc();
    const now = Date.now();
    this.lastOverflowAt = now;
    if (now - this.lastOverflowWarningAt >= OVERFLOW_WARNING_INTERVAL_MS) {
      logger.warn(
        {
          maxLoggers: this.config.syslogMaxLoggers,
          hostname: loggerKey,
          messagesSinceLastWarning: this.overflowMessages,
        },
        `Logger limit reached, writing messages of new hosts to ${OVERFLOW_LOGGER_NAME}.log`,
      );
      this.lastOverflowWarningAt = now;
      this.overflowMessages = 0;
    }
    return this.overflowLogger;
  }

  _newSyslogLogger(name) {
    return new SyslogLogger(this.config, name, (filePath) =>
      this.logZipper.queueForCompression(filePath),
    );
  }

  /**
   * Release loggers of hosts that sent nothing for SYSLOG_LOGGER_IDLE_TIMEOUT.
   * Must run right after a flush: only loggers with an empty buffer are
   * released, their file stays and is reopened with the next message.
   */
  _releaseIdleLoggers(now = Date.now()) {
    const idleTimeout = this.config.syslogLoggerIdleTimeout;
    if (!idleTimeout) {
      return [];
    }

    const released = [];
    for (const [key, syslogLogger] of this.loggers) {
      if (now - syslogLogger.lastActivityAt > idleTimeout && syslogLogger.buffer.length === 0) {
        this.loggers.delete(key);
        released.push(key);
      }
    }

    if (released.length > 0) {
      loggersReleased.inc({}, released.length);
      logger.info(
        { count: released.length, active: this.loggers.size },
        `Released ${released.length} idle loggers`,
      );
    }
    return released;
  }

  /**
   * All loggers including the overflow logger
   */
  _allLoggers() {
    const entries = Array.from(this.loggers.entries());
    if (this.overflowLogger) {
      entries.push([OVERFLOW_LOGGER_NAME, this.overflowLogger]);
    }
    return entries;
  }

  /**
   * Flush all buffered messages from all loggers
   */
  async _flushAllLoggers() {
    const promises = this._allLoggers().map(([name, syslogLogger]) => {
      logger.debug(`Flushing logger: ${name}`);
      return syslogLogger.flush().catch((error) => {
        logger.error({ err: error }, `Failed to flush ${name}`);
      });
    });

    await Promise.all(promises);
  }

  /**
   * Periodically flush all loggers
   * Should be called by setInterval
   */
  async periodicFlush() {
    try {
      await this._flushAllLoggers();
      this.lastFlushAt = Date.now();
      this._releaseIdleLoggers();
    } catch (error) {
      logger.error({ err: error }, 'Error during periodic flush');
    }
  }
}

export default SyslogManager;
