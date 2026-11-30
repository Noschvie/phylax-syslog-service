// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import path from 'path';
import { ZipArchive } from 'archiver';
import { getLogger } from '../utils/logger.js';
import WorkQueue from '../utils/workQueue.js';
import { compressionDuration, compressions } from '../metrics.js';

const logger = getLogger('LogZipper');

/**
 * Handles async compression of rotated log files
 * Uses work queue to process jobs sequentially
 */
class LogZipper {
  constructor(config) {
    this.config = config;
    this.workQueue = new WorkQueue('LogZipperQueue');
    this.isStopped = false;
    this.lastSuccessAt = null;
    this.lastFailure = null; // { at, file, message }
  }

  /**
   * Start the zipper service
   */
  start() {
    this.workQueue.start();
    logger.info('Log zipper started');
  }

  /**
   * Stop the zipper service gracefully
   * Safe to call multiple times (idempotent)
   */
  async stop() {
    if (this.isStopped) {
      logger.debug('Log zipper already stopped');
      return;
    }
    this.isStopped = true;

    await this.workQueue.stop();
    logger.info('Log zipper stopped');
  }

  /**
   * Queue a file for compression
   */
  queueForCompression(filePath) {
    if (!fs.existsSync(filePath)) {
      logger.warn(`File not found for compression: ${filePath}`);
      return;
    }

    const task = async () => {
      try {
        await compressionDuration.time(() => this._compressFile(filePath));
        compressions.inc({ result: 'success' });
        this.lastSuccessAt = Date.now();
      } catch (error) {
        compressions.inc({ result: 'failure' });
        this.lastFailure = {
          at: Date.now(),
          file: path.basename(filePath),
          message: error.message,
        };
        throw error;
      }
    };

    this.workQueue.enqueue(task, `compress:${path.basename(filePath)}`);
  }

  /**
   * Get zipper status
   */
  getStatus() {
    return {
      queue: this.workQueue.getStatus(),
    };
  }

  /**
   * Compress a single file to .zip
   */
  async _compressFile(filePath) {
    const zipPath = `${filePath}.zip`;

    try {
      logger.info(`Compressing: ${filePath}`);

      // Create output stream
      const output = fs.createWriteStream(zipPath);
      const archive = new ZipArchive({ zlib: { level: 9 } });

      return new Promise((resolve, reject) => {
        output.on('close', () => {
          logger.info(`Compression complete: ${zipPath} (${archive.pointer()} bytes)`);

          // Delete original file
          try {
            fs.unlinkSync(filePath);
            logger.debug(`Deleted original: ${filePath}`);
          } catch (error) {
            logger.warn({ err: error }, `Failed to delete original: ${filePath}`);
          }

          resolve();
        });

        archive.on('error', (error) => {
          logger.error({ err: error }, `Compression failed: ${filePath}`);
          reject(error);
        });

        output.on('error', (error) => {
          logger.error({ err: error }, `Output stream error: ${zipPath}`);
          reject(error);
        });

        archive.pipe(output);

        // Add file to archive with basename only (no directory)
        const basename = path.basename(filePath);
        archive.file(filePath, { name: basename });

        archive.finalize();
      });
    } catch (error) {
      logger.error({ err: error }, `Failed to compress: ${filePath}`);
      throw error;
    }
  }
}

export default LogZipper;
