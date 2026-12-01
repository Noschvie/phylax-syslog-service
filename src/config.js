// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import './utils/env.js';
import fs from 'fs';
import path from 'path';
import { fileURLToPath } from 'url';
import logger from './utils/logger.js';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
// src/config.js -> project root is one level up
const projectRoot = path.join(__dirname, '..');

// Validation helpers
const validatePort = (value, name) => {
  const port = parseInt(value, 10);
  if (Number.isNaN(port) || port < 1 || port > 65535) {
    throw new Error(`${name} must be a valid port (1-65535), got: ${value}`);
  }
  return port;
};

const validatePositiveNumber = (value, name, minValue = 0) => {
  const num = parseInt(value, 10);
  if (Number.isNaN(num) || num <= minValue) {
    throw new Error(`${name} must be > ${minValue}, got: ${value}`);
  }
  return num;
};

const validateNonNegativeNumber = (value, name) => {
  const num = parseInt(value, 10);
  if (Number.isNaN(num) || num < 0) {
    throw new Error(`${name} must be >= 0, got: ${value}`);
  }
  return num;
};

const validateDirectory = (dirPath, name) => {
  try {
    if (!fs.existsSync(dirPath)) {
      fs.mkdirSync(dirPath, { recursive: true });
      logger.info(`Created directory: ${dirPath}`);
    }
    // Check if writable
    fs.accessSync(dirPath, fs.constants.W_OK);
    return dirPath;
  } catch (error) {
    throw new Error(`${name} directory is not accessible: ${dirPath}. Error: ${error.message}`, {
      cause: error,
    });
  }
};

const validateBoolean = (value) => {
  if (value === 'true' || value === true) return true;
  if (value === 'false' || value === false) return false;
  throw new Error(`Expected boolean value, got: ${value}`);
};

// Build configuration
const config = {
  // Logging
  logLevel: process.env.LOG_LEVEL || 'info',
  logFormat: process.env.LOG_FORMAT || 'json',
  // Deprecated: NODE_ENV is replaced by LOG_FORMAT (kept for backward compatibility until phase 5)
  nodeEnv: process.env.NODE_ENV,

  // Syslog Service Configuration
  syslogPort: validatePort(process.env.SYSLOG_PORT || '514', 'SYSLOG_PORT'),
  syslogUdpBufferSize: validatePositiveNumber(
    process.env.SYSLOG_UDP_BUFFER_SIZE || '1048576',
    'SYSLOG_UDP_BUFFER_SIZE',
  ),

  // Log File Storage
  syslogLogDir: validateDirectory(
    process.env.SYSLOG_LOG_DIR || path.join(projectRoot, 'logs'),
    'SYSLOG_LOG_DIR',
  ),
  syslogFileSizeLimit: validatePositiveNumber(
    process.env.SYSLOG_FILE_SIZE_LIMIT || '52428800',
    'SYSLOG_FILE_SIZE_LIMIT',
    1048576, // At least 1 MB
  ),
  syslogLogFormat: process.env.SYSLOG_LOG_FORMAT || 'standard',
  // standard: TIMESTAMP HOSTNAME [TAG] MESSAGE
  // extended: RECEPTION_TIME SENDER_ADDRESS TIMESTAMP HOSTNAME [TAG] MESSAGE

  // Syslog Service Timings
  syslogFlushInterval: validatePositiveNumber(
    process.env.SYSLOG_FLUSH_INTERVAL || '5000',
    'SYSLOG_FLUSH_INTERVAL',
    0,
  ),

  // Logger limits: max. number of per-host loggers, release after idle time (0 = never)
  syslogMaxLoggers: validatePositiveNumber(
    process.env.SYSLOG_MAX_LOGGERS || '1000',
    'SYSLOG_MAX_LOGGERS',
    0,
  ),
  syslogLoggerIdleTimeout: validateNonNegativeNumber(
    process.env.SYSLOG_LOGGER_IDLE_TIMEOUT || '3600000',
    'SYSLOG_LOGGER_IDLE_TIMEOUT',
  ),

  // Message database for the Phylax Syslog Viewer, in addition to the files
  syslogDbEnabled: validateBoolean(process.env.SYSLOG_DB_ENABLED || 'false'),
  syslogDbPath: process.env.SYSLOG_DB_PATH || '/var/lib/phylax/syslog.db',
  syslogDbFlushInterval: validatePositiveNumber(
    process.env.SYSLOG_DB_FLUSH_INTERVAL || '1000',
    'SYSLOG_DB_FLUSH_INTERVAL',
    0,
  ),
  syslogDbRetentionDays: validateNonNegativeNumber(
    process.env.SYSLOG_DB_RETENTION_DAYS || '14',
    'SYSLOG_DB_RETENTION_DAYS',
  ),

  // Health and metrics endpoint (GET /health, GET /metrics)
  healthHost: process.env.HEALTH_HOST || '127.0.0.1',
  healthPort: validatePort(process.env.HEALTH_PORT || '8091', 'HEALTH_PORT'),

  // Heartbeat Monitoring (Optional)
  heartbeatEnabled: validateBoolean(process.env.HEARTBEAT_ENABLED || 'false'),
  heartbeatPort: validatePort(process.env.HEARTBEAT_PORT || '11514', 'HEARTBEAT_PORT'),
  heartbeatInterval: validatePositiveNumber(
    process.env.HEARTBEAT_INTERVAL || '5000',
    'HEARTBEAT_INTERVAL',
    0,
  ),
  heartbeatDestination: process.env.HEARTBEAT_DESTINATION || '127.0.0.1',

  // Log Retention: delete rotated files older than N days, 0 = keep forever
  syslogLogRetentionDays: validateNonNegativeNumber(
    process.env.SYSLOG_LOG_RETENTION_DAYS || '30',
    'SYSLOG_LOG_RETENTION_DAYS',
  ),
};

// Log all settings on startup
logger.info(
  {
    logLevel: config.logLevel,
    logFormat: config.logFormat,
    syslogPort: config.syslogPort,
    syslogLogDir: config.syslogLogDir,
    syslogFileSizeLimit: config.syslogFileSizeLimit,
    syslogFlushInterval: config.syslogFlushInterval,
    syslogLogRetentionDays: config.syslogLogRetentionDays,
    syslogMaxLoggers: config.syslogMaxLoggers,
    syslogLoggerIdleTimeout: config.syslogLoggerIdleTimeout,
    syslogDbEnabled: config.syslogDbEnabled,
    syslogDbPath: config.syslogDbEnabled ? config.syslogDbPath : undefined,
    syslogDbRetentionDays: config.syslogDbEnabled ? config.syslogDbRetentionDays : undefined,
    healthHost: config.healthHost,
    healthPort: config.healthPort,
    heartbeatEnabled: config.heartbeatEnabled,
  },
  'Configuration loaded',
);

export default config;
