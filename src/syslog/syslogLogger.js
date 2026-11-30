// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import path from 'path';
import { getLogger } from '../utils/logger.js';
import { linesDropped, linesWritten, rotations, writeDuration, writeErrors } from '../metrics.js';

const logger = getLogger('SyslogLogger');

// Upper bound for lines kept in memory when writes keep failing (e.g. disk full).
// Beyond this, the oldest lines are dropped so the process does not run out of memory.
const MAX_BUFFERED_LINES = 100000;

/**
 * Logger for a specific hostname/facility combination
 * Buffers messages and flushes to file periodically
 * Handles file rotation by date and size
 *
 * All file operations (append, rotate) are serialized through a promise chain,
 * so a rotation can never rename a file while a flush is still writing to it.
 * The in-memory buffer is swapped out synchronously before any write starts,
 * so messages arriving during a write are never lost.
 */
class SyslogLogger {
  constructor(config, name, onRotation) {
    this.config = config;
    this.name = name; // Usually hostname
    this.onRotation = onRotation; // Callback when file rotated
    this.buffer = [];
    this.bufferBytes = 0;
    this.lastRotationDate = this._getCurrentDate();
    this.logFilePath = this._getLogFilePath();
    this.isStopped = false;
    this.ioChain = Promise.resolve();
    this.lastActivityAt = Date.now();
    this.lastWriteError = null; // { at, message } of the last failed write, null after a success

    // Initialize file and pick up the size of an existing file (e.g. after a restart)
    this._ensureFileExists();
    this.currentFileSize = this._getExistingFileSize();

    // An existing file that was last written on an earlier day still has to be
    // rotated under that day with the next message.
    const lastWriteDate = this._getExistingFileDate();
    if (lastWriteDate && lastWriteDate < this.lastRotationDate) {
      this.lastRotationDate = lastWriteDate;
    }
  }

  /**
   * Add a message to the buffer
   */
  log(message) {
    if (this.isStopped) {
      logger.warn(`${this.name}: Logger stopped, ignoring message`);
      return;
    }
    this.lastActivityAt = Date.now();

    // Rotate before buffering, so a message from the new day never ends up
    // in the previous day's file.
    this._checkDateRotation();

    const formattedLine =
      this.config.syslogLogFormat === 'extended'
        ? message.getExtendedFormattedLine()
        : message.getFormattedLine();
    this.buffer.push(formattedLine);
    this.bufferBytes += Buffer.byteLength(formattedLine, 'utf-8') + 1; // +1 for newline

    this._checkSizeRotation();
  }

  /**
   * Flush buffered messages to file
   */
  flush() {
    const lines = this._takeBuffer();
    if (lines.length === 0) {
      return this.ioChain;
    }
    return this._enqueueIo(() => this._writeLines(lines));
  }

  /**
   * Stop logger and flush remaining messages
   */
  async stop() {
    this.isStopped = true;
    await this.flush();
    logger.info(`${this.name}: Logger stopped`);
  }

  /**
   * Get logger status
   */
  getStatus() {
    return {
      name: this.name,
      bufferSize: this.buffer.length,
      fileSize: this.currentFileSize,
      filePath: this.logFilePath,
      isStopped: this.isStopped,
      lastActivityAt: new Date(this.lastActivityAt).toISOString(),
    };
  }

  /**
   * Rotate when the calendar day has changed since the last rotation
   */
  _checkDateRotation() {
    const currentDate = this._getCurrentDate();
    if (currentDate === this.lastRotationDate) {
      return;
    }

    // The file being rotated contains the previous day's messages
    const fileDate = this.lastRotationDate;
    this.lastRotationDate = currentDate;
    logger.info(`${this.name}: Date changed, rotating file`);
    this._scheduleRotation(fileDate, 'daily');
  }

  /**
   * Rotate when the file (on disk + buffered) exceeds the size limit
   */
  _checkSizeRotation() {
    if (this.currentFileSize + this.bufferBytes > this.config.syslogFileSizeLimit) {
      logger.info(`${this.name}: File size limit reached, rotating file`);
      this._scheduleRotation(this.lastRotationDate, 'size');
    }
  }

  /**
   * Write the current buffer to the active file, then rotate it.
   * Size accounting is reset synchronously so subsequent messages are
   * measured against the new (empty) file.
   */
  _scheduleRotation(fileDate, reason) {
    const lines = this._takeBuffer();
    this.currentFileSize = 0;
    this._enqueueIo(async () => {
      await this._writeLines(lines);
      await this._rotateFile(fileDate, reason);
    });
  }

  /**
   * Take all buffered lines out of the buffer (synchronously)
   */
  _takeBuffer() {
    const lines = this.buffer;
    this.buffer = [];
    this.bufferBytes = 0;
    return lines;
  }

  /**
   * Run a file operation after all previously queued ones have finished.
   * Errors are handled inside the operations, so the chain never rejects.
   */
  _enqueueIo(operation) {
    this.ioChain = this.ioChain.then(operation).catch((error) => {
      logger.error({ err: error }, `${this.name}: File operation failed`);
    });
    return this.ioChain;
  }

  /**
   * Append lines to the active log file
   */
  async _writeLines(lines) {
    if (lines.length === 0) {
      return;
    }

    try {
      await writeDuration.time(() =>
        fs.promises.appendFile(this.logFilePath, `${lines.join('\n')}\n`, 'utf-8'),
      );
      linesWritten.inc({}, lines.length);
      this.lastWriteError = null;
      const stats = await fs.promises.stat(this.logFilePath);
      this.currentFileSize = stats.size;
      logger.debug(`${this.name}: Flushed ${lines.length} messages`);
    } catch (error) {
      // Keep the lines (in front of newer ones) so the next flush retries them
      writeErrors.inc();
      this.lastWriteError = { at: Date.now(), message: error.message };
      this._restoreLines(lines);
      logger.error({ err: error }, `${this.name}: Failed to flush messages`);
    }
  }

  /**
   * Put lines that could not be written back in front of the buffer
   */
  _restoreLines(lines) {
    let restored = lines.concat(this.buffer);
    if (restored.length > MAX_BUFFERED_LINES) {
      const dropped = restored.length - MAX_BUFFERED_LINES;
      restored = restored.slice(dropped);
      linesDropped.inc({}, dropped);
      logger.error(`${this.name}: Write buffer full, dropped ${dropped} oldest messages`);
    }
    this.buffer = restored;
    this.bufferBytes = restored.reduce(
      (sum, line) => sum + Buffer.byteLength(line, 'utf-8') + 1,
      0,
    );
  }

  /**
   * Rotate the current log file
   * @param {string} fileDate - Date (YYYY-MM-DD) of the messages in the file being rotated
   * @param {string} reason - daily or size (for metrics)
   */
  async _rotateFile(fileDate, reason) {
    try {
      let stats;
      try {
        stats = await fs.promises.stat(this.logFilePath);
      } catch {
        this.currentFileSize = 0;
        return;
      }

      // Nothing to rotate - avoid creating empty archives
      if (stats.size === 0) {
        return;
      }

      const rotatedPath = await this._getRotatedFilePath(fileDate);
      await fs.promises.rename(this.logFilePath, rotatedPath);
      logger.info(`${this.name}: File rotated to ${rotatedPath}`);
      rotations.inc({ reason });

      // Callback to trigger compression
      if (this.onRotation) {
        this.onRotation(rotatedPath);
      }
    } catch (error) {
      logger.error({ err: error }, `${this.name}: Failed to rotate file`);
    } finally {
      this._ensureFileExists();
      this.currentFileSize = this._getExistingFileSize();
    }
  }

  /**
   * Ensure the log file exists
   */
  _ensureFileExists() {
    const dir = path.dirname(this.logFilePath);
    if (!fs.existsSync(dir)) {
      fs.mkdirSync(dir, { recursive: true });
    }

    if (!fs.existsSync(this.logFilePath)) {
      fs.writeFileSync(this.logFilePath, '');
    }
  }

  /**
   * Size of the active log file on disk (0 if missing)
   */
  _getExistingFileSize() {
    try {
      return fs.statSync(this.logFilePath).size;
    } catch {
      return 0;
    }
  }

  /**
   * Local date (YYYY-MM-DD) of the last write to a non-empty active file, or null
   */
  _getExistingFileDate() {
    try {
      const stats = fs.statSync(this.logFilePath);
      return stats.size > 0 ? this._formatDate(stats.mtime) : null;
    } catch {
      return null;
    }
  }

  /**
   * Sanitize hostname to prevent path traversal
   */
  _getSanitizedName() {
    return SyslogLogger.sanitizeName(this.name);
  }

  /**
   * File-system safe form of a hostname, used for the file name
   */
  static sanitizeName(name) {
    return name.replace(/[^a-zA-Z0-9._-]/g, '_');
  }

  /**
   * Get the current log file path
   */
  _getLogFilePath() {
    return path.join(this.config.syslogLogDir, `${this._getSanitizedName()}.log`);
  }

  /**
   * Get a rotated file path for the given date that does not collide with an
   * earlier rotation of the same day (neither as .log nor as compressed .zip).
   * First rotation: name.YYYY-MM-DD.log, further ones: name.YYYY-MM-DD.1.log, ...
   */
  async _getRotatedFilePath(fileDate) {
    const base = path.join(this.config.syslogLogDir, `${this._getSanitizedName()}.${fileDate}`);
    for (let index = 0; ; index += 1) {
      const candidate = index === 0 ? `${base}.log` : `${base}.${index}.log`;

      if (!(await this._exists(candidate)) && !(await this._exists(`${candidate}.zip`))) {
        return candidate;
      }
    }
  }

  async _exists(filePath) {
    try {
      await fs.promises.access(filePath);
      return true;
    } catch {
      return false;
    }
  }

  /**
   * Get the current date in YYYY-MM-DD format (using local time, not UTC)
   */
  _getCurrentDate() {
    return this._formatDate(new Date());
  }

  _formatDate(date) {
    const year = date.getFullYear();
    const month = String(date.getMonth() + 1).padStart(2, '0');
    const day = String(date.getDate()).padStart(2, '0');
    return `${year}-${month}-${day}`;
  }
}

export default SyslogLogger;
