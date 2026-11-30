// SPDX-FileCopyrightText: 2026 Norbert
// SPDX-License-Identifier: AGPL-3.0-or-later

import http from 'node:http';

import logger from './utils/logger.js';
import config from './config.js';
import SyslogManager from './syslog/syslogManager.js';
import HeartbeatSender from './heartbeat/heartbeatSender.js';

let manager = null;
let heartbeatSender = null;
let flushInterval = null;

const healthServer = http.createServer((req, res) => {
  if (req.url !== '/health') {
    res.writeHead(404);
    return res.end();
  }
  const status = manager.getStatus();
  if (status.syslogService.isRunning) {
    res.writeHead(200);
    res.end('OK');
  } else {
    res.writeHead(503);
    res.end('NOT READY');
  }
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

      if (healthServer.listening) {
        healthServer.close();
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
    logger.info('Phylax Syslog Service - Starting');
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

    // A failing health endpoint (e.g. port already in use) must not take down
    // the syslog receiver - Docker will report the container as unhealthy instead.
    healthServer.on('error', (error) => {
      logger.error({ err: error }, 'Health server error');
    });
    healthServer.listen(8080, '127.0.0.1');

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
