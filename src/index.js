// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import logger from './utils/logger.js';
import config from './config.js';
import SyslogManager from './syslog/syslogManager.js';
import HeartbeatSender from './heartbeat/heartbeatSender.js';
import { createHttpServer } from './httpServer.js';
import { evaluateHealth } from './health.js';
import { registry } from './metrics.js';
import { appVersion } from './utils/version.js';

let manager = null;
let heartbeatSender = null;
let flushInterval = null;

const httpServer = createHttpServer({
  getHealth: () => evaluateHealth({ manager, config }),
  renderMetrics: () => registry.render(),
});

let shutdownPromise = null;

/**
 * Shut down gracefully and exit.
 *
 * Runs only once: further signals or errors during the shutdown are logged,
 * an error still turns the final exit code into 1.
 *
 * @param {string} reason - Signal or error type that triggered the shutdown
 * @param {number} exitCode - 0 for a regular stop, 1 after a fatal error
 */
function gracefulShutdown(reason, exitCode = 0) {
  if (exitCode !== 0) {
    process.exitCode = exitCode;
  }

  if (shutdownPromise) {
    logger.warn({ reason }, 'Shutdown already in progress');
    return shutdownPromise;
  }

  shutdownPromise = (async () => {
    logger.info({ reason, exitCode }, `Received ${reason}, starting graceful shutdown`);

    try {
      if (flushInterval) {
        clearInterval(flushInterval);
      }

      if (heartbeatSender) {
        await heartbeatSender.stop();
      }

      if (httpServer.listening) {
        httpServer.close();
      }

      // Stops receiving, flushes all loggers, waits for compression
      if (manager) {
        await manager.stop();
      }
    } catch (error) {
      logger.error({ err: error }, 'Error during shutdown');
      process.exitCode = 1;
    }

    logger.info({ exitCode: process.exitCode ?? 0 }, 'Application shutdown complete');
    process.exit();
  })();

  return shutdownPromise;
}

/**
 * Handle uncaught exceptions
 */
process.on('uncaughtException', (error) => {
  logger.fatal({ err: error }, 'Uncaught exception');
  gracefulShutdown('uncaughtException', 1);
});

/**
 * Handle unhandled promise rejections
 */
process.on('unhandledRejection', (reason) => {
  logger.fatal({ err: reason }, 'Unhandled rejection');
  gracefulShutdown('unhandledRejection', 1);
});

/**
 * Set up signal handlers
 */
process.on('SIGTERM', () => gracefulShutdown('SIGTERM'));
process.on('SIGINT', () => gracefulShutdown('SIGINT'));

/**
 * Main application startup
 */
async function main() {
  try {
    logger.info('='.repeat(60));
    logger.info(`Phylax Syslog Service ${appVersion} - Starting`);
    logger.info('='.repeat(60));

    // Create and start manager
    manager = new SyslogManager(config);
    await manager.start();

    // Create and start heartbeat sender
    heartbeatSender = new HeartbeatSender(config);
    await heartbeatSender.start();

    // Set up periodic flush interval
    flushInterval = setInterval(async () => {
      await manager.periodicFlush();
    }, config.syslogFlushInterval);

    httpServer.listen(config.healthPort, config.healthHost, () => {
      logger.info(
        `Health and metrics on http://${config.healthHost}:${config.healthPort} (/health, /metrics)`,
      );
    });

    logger.info('Application fully started and ready to receive syslog messages');
    logger.info(`Listening on port ${config.syslogPort} (UDP)`);
    logger.info(`Log directory: ${config.syslogLogDir}`);
    logger.info(`Flush interval: ${config.syslogFlushInterval}ms`);
    logger.info('='.repeat(60));
  } catch (error) {
    logger.fatal({ err: error }, 'Failed to start application');
    process.exit(1);
  }
}

// Start application
main();
