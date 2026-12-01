#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Golden Corpus Generator
 *
 * Generates test cases from the Node.js implementation:
 * - raw datagrams (as received)
 * - expected output lines (standard and extended format)
 * - parsed fields as JSON
 *
 * Output: test/contract/corpus/{name}.json
 * - datagram: raw bytes as hex string
 * - receptionTime: ISO 8601 UTC
 * - senderAddr: IP address
 * - outputs:
 *   - standard: expected output line
 *   - extended: expected output line
 * - parsed:
 *   - hostname, priority, facility, level, tag, message, timestamp, etc.
 */

import fs from 'fs';
import path from 'path';
import { fileURLToPath } from 'url';
import SyslogMessage from '../../src/syslog/syslogMessage.js';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

const CORPUS_DIR = path.join(__dirname, 'corpus');

// Ensure corpus directory exists
if (!fs.existsSync(CORPUS_DIR)) {
  fs.mkdirSync(CORPUS_DIR, { recursive: true });
}

/**
 * Convert a string to hex representation (for raw datagrams)
 */
function toHex(str) {
  return Buffer.from(str).toString('hex');
}

/**
 * Convert hex back to string (unused, kept for reference)
 */
function _fromHex(hex) {
  return Buffer.from(hex, 'hex').toString('utf-8');
}

/**
 * Escape control characters for output format (rsyslog style)
 * Line breaks are \n (#012), tabs stay as-is
 */
function escapeControlChars(str) {
  if (!str) return str;
  // eslint-disable-next-line no-control-regex
  return str.replace(/[\x00-\x08\x0b-\x0c\x0e-\x1f\x7f]/g, (char) => {
    const code = char.charCodeAt(0).toString(8).padStart(3, '0');
    return `#${code}`;
  });
}

/**
 * Format output line in standard or extended format
 */
function formatOutputLine(message, format = 'standard') {
  if (!message || !message.timestamp) {
    return '';
  }

  const year = message.timestamp.getFullYear();
  const month = String(message.timestamp.getMonth() + 1).padStart(2, '0');
  const day = String(message.timestamp.getDate()).padStart(2, '0');
  const hours = String(message.timestamp.getHours()).padStart(2, '0');
  const minutes = String(message.timestamp.getMinutes()).padStart(2, '0');
  const seconds = String(message.timestamp.getSeconds()).padStart(2, '0');
  const millis = String(message.timestamp.getMilliseconds()).padStart(3, '0');

  const timestamp = `${year}-${month}-${day} ${hours}:${minutes}:${seconds}.${millis}`;
  const hostname = message.hostname || 'unknown';
  const tag = message.tag ? `[${message.tag}]` : '';
  const messageText = escapeControlChars(message.message || '');

  if (format === 'extended') {
    const priority = String(message.priority).padStart(3, '0');
    const facility = String(message.facility).padStart(2, '0');
    const level = String(message.level).padStart(1, '0');
    return `${timestamp} ${priority} ${facility} ${level} ${hostname}${tag} ${messageText}`;
  }

  // standard format
  return `${timestamp} ${hostname}${tag} ${messageText}`;
}

/**
 * Create a test case from a raw datagram
 */
function createTestCase(name, rawDatagram, receptionTime, senderAddr = '192.0.2.1') {
  // Parse with the Node.js implementation
  const message = new SyslogMessage(rawDatagram, receptionTime);

  const testCase = {
    name,
    datagram: {
      raw: rawDatagram,
      hex: toHex(rawDatagram),
    },
    receptionTime: receptionTime.toISOString(),
    senderAddr,
    outputs: {
      standard: formatOutputLine(message, 'standard'),
      extended: formatOutputLine(message, 'extended'),
    },
    parsed: {
      hostname: message.hostname || null,
      priority: message.priority,
      facility: message.facility,
      facilityName: message.facilityName || null,
      level: message.level,
      levelName: message.levelName || null,
      tag: message.tag || null,
      message: message.message || null,
      timestamp: message.timestamp.toISOString(),
      parseError: message.parseError || false,
    },
  };

  return testCase;
}

/**
 * Save test case to JSON file
 */
function saveTestCase(testCase) {
  const filename = path.join(CORPUS_DIR, `${testCase.name}.json`);
  fs.writeFileSync(filename, JSON.stringify(testCase, null, 2) + '\n');
  console.log(`Generated: ${filename}`);
}

/**
 * Generate golden corpus from real-world and edge-case examples
 */
function generateCorpus() {
  const baseTime = new Date('2026-12-01T12:00:00Z');
  const testCases = [];

  // RFC 3164 - Basic
  testCases.push(
    createTestCase('rfc3164_basic', '<14>Dec  1 12:00:00 server01 MyApp: Hello World', baseTime),
  );

  // RFC 3164 - With PID in tag
  testCases.push(
    createTestCase(
      'rfc3164_with_pid',
      '<14>Dec  1 12:00:01 server01 MyApp[1234]: Message with PID',
      baseTime,
    ),
  );

  // RFC 3164 - Without tag
  testCases.push(
    createTestCase('rfc3164_no_tag', '<14>Dec  1 12:00:02 server01 Raw message', baseTime),
  );

  // RFC 3164 - Single digit day
  testCases.push(
    createTestCase(
      'rfc3164_single_day',
      '<14>Dec  5 12:00:03 server01 app: Single digit day',
      baseTime,
    ),
  );

  // RFC 5424 - ISO timestamp with timezone
  testCases.push(
    createTestCase(
      'rfc5424_iso',
      '<134>1 2026-12-01T12:00:00.123456+01:00 tasmota-sensor tasmota - - - MQT: tele/sensor/STATE = {"test":"value"}',
      baseTime,
    ),
  );

  // RFC 5424 - With structured data
  testCases.push(
    createTestCase(
      'rfc5424_structured',
      '<134>1 2026-12-01T12:00:00Z device01 - - [exampleSD@32473 iut="3" eventSource="Application" eventID="1011"] data',
      baseTime,
    ),
  );

  // RFC 5424 - NILVALUE
  testCases.push(
    createTestCase('rfc5424_nilvalue', '<134>1 2026-12-01T12:00:00Z device01 - - - -', baseTime),
  );

  // Phylax ISO format
  testCases.push(
    createTestCase(
      'phylax_iso',
      '[192.0.2.1] 2026-12-01 12:00:00,123 sender message content here',
      baseTime,
    ),
  );

  // Invalid UTF-8 (replacement characters)
  const invalidUtf8 = '<14>Dec  1 12:00:04 server01 app: Text with \xFF \xFE bytes';
  testCases.push(createTestCase('invalid_utf8', invalidUtf8, baseTime));

  // Multi-line message (line breaks preserved in message)
  testCases.push(
    createTestCase(
      'multiline',
      '<14>Dec  1 12:00:05 server01 app: Line 1\nLine 2\nLine 3',
      baseTime,
    ),
  );

  // Message with trailing newlines
  testCases.push(
    createTestCase('trailing_newline', '<14>Dec  1 12:00:06 server01 app: Message\n\n', baseTime),
  );

  // Message with trailing \r\n
  testCases.push(
    createTestCase('trailing_crlf', '<14>Dec  1 12:00:07 server01 app: Message\r\n', baseTime),
  );

  // Message with trailing \0
  testCases.push(
    createTestCase('trailing_null', '<14>Dec  1 12:00:08 server01 app: Message\x00', baseTime),
  );

  // Control characters in message
  testCases.push(
    createTestCase(
      'control_chars',
      '<14>Dec  1 12:00:09 server01 app: Tab\there, bell\x07, escape\x1b[31m',
      baseTime,
    ),
  );

  // Very long hostname
  const longHostname = 'a'.repeat(255);
  testCases.push(
    createTestCase(
      'long_hostname',
      `<14>Dec  1 12:00:10 ${longHostname} app: Long hostname`,
      baseTime,
    ),
  );

  // Very long message
  const longMessage = 'x'.repeat(5000);
  testCases.push(
    createTestCase('long_message', `<14>Dec  1 12:00:11 server01 app: ${longMessage}`, baseTime),
  );

  // Empty message
  testCases.push(createTestCase('empty_message', '<14>Dec  1 12:00:12 server01 app: ', baseTime));

  // Just priority (fallback)
  testCases.push(createTestCase('just_priority', '<14>', baseTime));

  // Completely invalid format (fallback)
  testCases.push(
    createTestCase('invalid_format', 'This is not a valid syslog message at all', baseTime),
  );

  // Priority edge cases: min and max
  testCases.push(
    createTestCase('priority_min', '<0>Dec  1 12:00:13 server01 app: Min priority', baseTime),
  );
  testCases.push(
    createTestCase('priority_max', '<191>Dec  1 12:00:14 server01 app: Max priority', baseTime),
  );

  // RFC 3164 - Year inference (across year boundary)
  const decemberEnd = new Date('2026-12-31T23:59:00Z');
  const _januaryStart = new Date('2027-01-01T00:00:30Z');
  testCases.push(
    createTestCase(
      'year_inference_dec_to_jan',
      '<14>Jan  1 00:00:05 server01 app: New year',
      decemberEnd,
    ),
  );

  // Message with spaces in tag
  testCases.push(
    createTestCase(
      'tag_no_space',
      '<14>Dec  1 12:00:15 server01 "My App": Message with quoted tag',
      baseTime,
    ),
  );

  // Save all test cases
  testCases.forEach(saveTestCase);

  console.log(`\nGenerated ${testCases.length} corpus test cases`);
}

// Run generator
generateCorpus();
