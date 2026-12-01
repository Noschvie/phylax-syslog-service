// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import './env.js';
import pino from 'pino';

// Get log format: LOG_FORMAT takes precedence, NODE_ENV is deprecated fallback
let logFormat = process.env.LOG_FORMAT;
if (!logFormat && process.env.NODE_ENV) {
  // Deprecation fallback: NODE_ENV=development → LOG_FORMAT=text
  if (process.env.NODE_ENV === 'development') {
    logFormat = 'text';
    console.warn(
      'WARNING: NODE_ENV is deprecated for log format. Use LOG_FORMAT=text or LOG_FORMAT=json instead.',
    );
  } else {
    logFormat = 'json';
  }
}
logFormat = logFormat || 'json'; // default

// Validate LOG_FORMAT
if (logFormat !== 'json' && logFormat !== 'text') {
  console.error(`ERROR: Invalid LOG_FORMAT="${logFormat}". Must be "json" or "text".`);
  console.error('Note: SYSLOG_LOG_FORMAT controls the format of syslog output files.');
  process.exit(1);
}

const logger = pino({
  level: process.env.LOG_LEVEL || 'info',
  transport:
    logFormat === 'text'
      ? { target: 'pino-pretty', options: { colorize: true } }
      : undefined,
});

export default logger;

export const getLogger = (name) => logger.child({ component: name });
