#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Golden Corpus Generator
 *
 * Records how the Node.js implementation (the reference) handles a datagram:
 * the parsed fields and the exact log lines it writes in the standard and the
 * extended format. The Go service is tested against these files
 * (service/internal/message/corpus_test.go).
 *
 * The datagrams are decoded like the Node.js service does it
 * (buffer.toString('utf-8')), so invalid UTF-8 bytes are covered.
 * RFC 3164 timestamps carry no zone and are read as local time; the corpus is
 * generated in the zone of TIME_ZONE, which is stored in every file.
 *
 * Output: test/contract/corpus/<name>.json
 * Usage:  node test/contract/corpus.generator.js
 */

import fs from 'fs';
import path from 'path';
import { fileURLToPath } from 'url';

const TIME_ZONE = 'Europe/Berlin';
// Before the first Date is created
process.env.TZ = TIME_ZONE;

const { default: SyslogMessage } = await import('../../src/syslog/syslogMessage.js');

const CORPUS_DIR = path.join(path.dirname(fileURLToPath(import.meta.url)), 'corpus');

const BASE_TIME = new Date('2026-12-01T12:00:00Z');
const SENDER = '192.0.2.1';

/**
 * @param {string} name - file name without .json
 * @param {string|Buffer} datagram - bytes as received
 * @param {object} [options] - receptionTime (Date), sender (string or null)
 */
function createTestCase(name, datagram, { receptionTime = BASE_TIME, sender = SENDER } = {}) {
  const bytes = Buffer.isBuffer(datagram) ? datagram : Buffer.from(datagram, 'utf-8');
  const raw = bytes.toString('utf-8');
  const message = new SyslogMessage(raw, receptionTime, sender);

  return {
    name,
    timeZone: TIME_ZONE,
    datagram: { raw, hex: bytes.toString('hex') },
    receptionTime: receptionTime.toISOString(),
    senderAddr: sender,
    outputs: {
      standard: message.getFormattedLine(),
      extended: message.getExtendedFormattedLine(),
    },
    parsed: {
      format: message.format,
      hostname: message.hostname,
      priority: message.priority,
      facility: message.facility,
      facilityName: message.facilityName,
      level: message.level,
      levelName: message.levelName,
      tag: message.tag,
      message: message.message,
      structuredData: message.structuredData,
      timestamp: message.timestamp.toISOString(),
      parseError: Boolean(message.parseError),
    },
  };
}

const cases = [
  // --- RFC 3164 ---------------------------------------------------------------
  ['rfc3164_basic', '<14>Dec  1 12:00:00 server01 MyApp: Hello World'],
  ['rfc3164_with_pid', '<14>Dec  1 12:00:01 server01 MyApp[1234]: Message with PID'],
  ['rfc3164_no_tag', '<14>Dec  1 12:00:02 server01 Raw message'],
  ['rfc3164_single_day', '<14>Dec  5 12:00:03 server01 app: Single digit day'],
  ['rfc3164_hostname_only', '<14>Dec  1 12:00:04 server01'],
  ['rfc3164_invalid_month', '<14>Foo  1 12:00:00 server01 app: unknown month'],
  ['rfc3164_tag_no_space', '<14>Dec  1 12:00:15 server01 "My App": Message with quoted tag'],
  ['rfc3164_tag_without_message', '<14>Dec  1 12:00:16 server01 app:'],
  ['multiline', '<14>Dec  1 12:00:05 server01 app: Line 1\nLine 2\nLine 3'],
  ['trailing_newline', '<14>Dec  1 12:00:06 server01 app: Message\n\n'],
  ['trailing_crlf', '<14>Dec  1 12:00:07 server01 app: Message\r\n'],
  ['trailing_null', '<14>Dec  1 12:00:08 server01 app: Message\x00'],
  [
    'control_chars',
    '<14>Dec  1 12:00:09 server01 app: Tab\there, bell\x07, escape\x1b[31m, del\x7f',
  ],
  ['control_chars_in_header', '<14>Dec  1 12:00:09 ser\x01ver ap\x02p: header with control chars'],
  ['empty_message', '<14>Dec  1 12:00:12 server01 app: '],
  ['long_hostname', `<14>Dec  1 12:00:10 ${'a'.repeat(255)} app: Long hostname`],
  ['long_message', `<14>Dec  1 12:00:11 server01 app: ${'x'.repeat(5000)}`],
  ['priority_min', '<0>Dec  1 12:00:13 server01 app: Min priority'],
  ['priority_max', '<191>Dec  1 12:00:14 server01 app: Max priority'],
  ['priority_unknown_facility', '<999>Dec  1 12:00:14 server01 app: Facility out of range'],
  ['umlauts', '<15>Dec  1 11:09:00 kitchen-display app: Grüße aus der Küche – ✓'],
  [
    'invalid_utf8',
    Buffer.concat([
      Buffer.from('<14>Dec  1 12:00:04 server01 app: bytes '),
      Buffer.from([0xff, 0x20, 0xfe, 0x20, 0xc3, 0x28, 0x20, 0xe2, 0x82, 0x20, 0xf0, 0x9f, 0x98]),
      Buffer.from(' end'),
    ]),
  ],
  // Year inference: the year closest to the reception time
  [
    'year_inference_dec_to_jan',
    '<14>Jan  1 00:00:05 server01 app: New year',
    { receptionTime: new Date('2026-12-31T22:59:00Z') }, // 23:59 local
  ],
  [
    'year_inference_jan_to_dec',
    '<14>Dec 31 23:59:58 server01 app: Old year',
    { receptionTime: new Date('2026-12-31T23:00:01Z') }, // 00:00:01 local on 1 January 2027
  ],
  // DST switch in Europe/Berlin (2027-03-28 02:00 -> 03:00)
  [
    'summer_time',
    '<14>Jun 15 14:30:00 server01 app: summer',
    { receptionTime: new Date('2026-06-15T12:30:00Z') },
  ],

  // --- RFC 5424 ---------------------------------------------------------------
  [
    'rfc5424_iso',
    '<134>1 2026-12-01T12:00:00.123456+01:00 tasmota-sensor tasmota - - - MQT: tele/sensor/STATE = {"test":"value"}',
  ],
  [
    'rfc5424_structured',
    '<134>1 2026-12-01T12:00:00Z device01 - - [exampleSD@32473 iut="3" eventSource="Application" eventID="1011"] data',
  ],
  [
    'rfc5424_procid_msgid',
    '<165>1 2026-12-01T10:03:00.003Z router evntslog 812 ID47 [exampleSDID@32473 iut="3" eventSource="Application"] An application event log entry',
  ],
  [
    'rfc5424_sd_escaped',
    '<14>1 2026-12-01T12:00:00Z host app - - [a@1 x="quote \\" bracket \\] backslash \\\\ end"][b@2 y="two"] after sd',
  ],
  ['rfc5424_sd_unterminated', '<14>1 2026-12-01T12:00:00Z host app - - [a@1 x="open'],
  ['rfc5424_sd_no_message', '<14>1 2026-12-01T12:00:00Z host app - - [a@1 x="1"]'],
  ['rfc5424_nilvalue', '<134>1 2026-12-01T12:00:00Z device01 - - - -'],
  ['rfc5424_nil_timestamp', '<14>1 - host app - - - timestamp is nil'],
  ['rfc5424_nil_hostname', '<14>1 2026-12-01T12:00:00Z - app - - - hostname is nil'],
  [
    'rfc5424_no_structured_data',
    '<14>1 2026-12-01T12:00:00Z host app - - message right after msgid',
  ],
  ['rfc5424_bom', '<14>1 2026-12-01T12:00:00Z host app - - - ﻿with byte order mark'],
  ['rfc5424_multiline', '<14>1 2026-12-01T12:00:00Z host app - - - first\nsecond'],
  [
    'rfc5424_offset_negative',
    '<14>1 2026-12-01T08:30:00.123456789-03:30 host app - - - negative offset',
  ],
  ['rfc5424_lowercase_z', '<14>1 2026-12-01t12:00:00z host app - - - lower case'],
  ['rfc5424_version_two_digits', '<14>12 2026-12-01T12:00:00Z host app - - - version 12'],
  ['rfc5424_leading_space', '<14> 1 2026-12-01T12:00:00Z host app - - - leading space'],
  ['rfc5424_invalid_timestamp', '<14>1 2026-12-01 12:00:00 host app - - - not RFC 3339'],
  ['rfc5424_header_only', '<14>1 2026-12-01T12:00:00Z'],
  ['rfc5424_extra_spaces', '<14>1  2026-12-01T12:00:00Z  host  app  -  -  -  spaces'],

  // --- Phylax format (<PRI>YYYY-MM-DD HH:mm:ss,fff HOSTNAME TAG: MESSAGE) ---------
  ['phylax_basic', '<14>2026-12-01 11:07:00,123 nas backup: Backup finished'],
  [
    'phylax_multiline',
    '<14>2026-12-01 11:07:00,123 nas backup: Backup finished\nfiles: 1234\nsize: 5 GB',
  ],
  ['phylax_no_tag', '<14>2026-12-01 11:07:00,456 nas no tag here'],
  ['phylax_without_priority', '[192.0.2.1] 2026-12-01 12:00:00,123 sender message content here'],

  // --- Fallback ---------------------------------------------------------------
  ['just_priority', '<14>'],
  ['invalid_format', 'This is not a valid syslog message at all'],
  ['fallback_without_sender', 'no sender address', { sender: null }],
  ['fallback_control_chars', 'raw\x01text\nwith line break'],
  ['priority_not_a_number', '<abc>Dec  1 12:00:00 server01 app: bad priority'],
];

fs.rmSync(CORPUS_DIR, { recursive: true, force: true });
fs.mkdirSync(CORPUS_DIR, { recursive: true });
for (const [name, datagram, options] of cases) {
  const testCase = createTestCase(name, datagram, options);
  fs.writeFileSync(path.join(CORPUS_DIR, `${name}.json`), `${JSON.stringify(testCase, null, 2)}\n`);
}
console.log(`Generated ${cases.length} corpus test cases in ${CORPUS_DIR}`);
