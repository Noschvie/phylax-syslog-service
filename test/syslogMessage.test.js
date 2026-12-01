// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import SyslogMessage, { SyslogFacility, SyslogLevel } from '../src/syslog/syslogMessage.js';

describe('SyslogMessage', () => {
  describe('RFC 3164 Parsing', () => {
    test('should parse valid RFC 3164 message', () => {
      const msg = new SyslogMessage('<14>Jul 24 10:30:45 server01 MyApp: Hello World');

      expect(msg.priority).toBe(14);
      expect(msg.facility).toBe(1); // USER
      expect(msg.level).toBe(6); // INFO
      expect(msg.facilityName).toBe('USER');
      expect(msg.levelName).toBe('INFO');
      expect(msg.hostname).toBe('server01');
      expect(msg.tag).toBe('MyApp');
      expect(msg.message).toBe('Hello World');
    });

    test('should extract priority correctly', () => {
      const msg = new SyslogMessage('<134>Jul 24 10:30:45 server01 MyApp: Hello');

      expect(msg.priority).toBe(134);
      expect(msg.facility).toBe(16); // LOCAL0
      expect(msg.level).toBe(6); // INFO
    });

    test('should handle message with brackets in tag', () => {
      const msg = new SyslogMessage('<14>Jul 24 10:30:45 server01 MyApp[1234]: Hello');

      expect(msg.tag).toBe('MyApp');
      expect(msg.message).toBe('Hello');
    });

    test('should handle message without tag', () => {
      const msg = new SyslogMessage('<14>Jul 24 10:30:45 server01 Hello World');

      expect(msg.hostname).toBe('server01');
      expect(msg.message).toBe('Hello World');
    });

    test('should use reception time if parsing fails', () => {
      const customTime = new Date('2024-07-24T10:00:00Z');
      const msg = new SyslogMessage('Invalid message format', customTime);

      expect(msg.timestamp.toISOString()).toBe(customTime.toISOString());
      expect(msg.parseError).toBeTruthy();
    });

    test('should handle single digit day', () => {
      const msg = new SyslogMessage('<14>Jul  5 10:30:45 server01 MyApp: Hello');

      expect(msg.hostname).toBe('server01');
      expect(msg.message).toBe('Hello');
    });

    describe('year inference (RFC 3164 has no year)', () => {
      // Local times, as the parser builds them in the TZ of the process
      const yearOf = (raw, reception) =>
        new SyslogMessage(raw, reception).timestamp.getFullYear();

      test('keeps the current year when the sender clock is slightly ahead', () => {
        const reception = new Date(2026, 11, 1, 2, 15, 0);
        expect(yearOf('<14>Dec  1 02:15:05 server01 app: ahead 5 s', reception)).toBe(2026);
        expect(yearOf('<14>Dec  1 02:20:02 server01 app: ahead 5 min', reception)).toBe(2026);
        expect(yearOf('<14>Dec  2 01:00:00 server01 app: ahead a day', reception)).toBe(2026);
      });

      test('uses the previous year for a late message across New Year', () => {
        const reception = new Date(2027, 0, 1, 0, 0, 30);
        expect(yearOf('<14>Dec 31 23:59:58 server01 app: old year', reception)).toBe(2026);
      });

      test('uses the next year when the sender is already in the new year', () => {
        const reception = new Date(2026, 11, 31, 23, 59, 50);
        expect(yearOf('<14>Jan  1 00:00:05 server01 app: new year', reception)).toBe(2027);
      });

      test('uses the previous year for a message from months ago', () => {
        const reception = new Date(2026, 2, 1, 12, 0, 0); // 1 March
        expect(yearOf('<14>Dec 25 10:30:45 server01 app: buffered', reception)).toBe(2025);
      });

      test('keeps the exact time stamp', () => {
        const reception = new Date(2026, 11, 1, 2, 15, 0);
        const msg = new SyslogMessage('<14>Dec  1 02:15:05 server01 app: x', reception);
        expect(msg.timestamp.getTime()).toBe(new Date(2026, 11, 1, 2, 15, 5).getTime());
      });
    });
  });

  describe('RFC 5424 Parsing', () => {
    test('should parse RFC 5424 format with ISO timestamp', () => {
      const msg = new SyslogMessage(
        '<134>1 2026-07-24T20:17:27.953000+01:00 tasmota-9FBF00-7936 tasmota - - - MQT: tele/tasmota_9FBF00/STATE = {"test":"value"}',
      );

      expect(msg.priority).toBe(134);
      expect(msg.facility).toBe(16); // LOCAL0
      expect(msg.level).toBe(6); // INFO
      expect(msg.hostname).toBe('tasmota-9FBF00-7936');
      expect(msg.tag).toBe('tasmota');
      expect(msg.message).toContain('MQT:');
      expect(msg.message).not.toContain('<134>');
    });

    test('should parse RFC 5424 format without tag', () => {
      const msg = new SyslogMessage(
        '<14>1 2026-07-24T20:17:27.953000+01:00 server01 - - - Raw message',
      );

      expect(msg.hostname).toBe('server01');
      expect(msg.tag).toBeNull();
      expect(msg.message).toBe('Raw message');
    });

    test('should parse UTC timestamps with "Z"', () => {
      const msg = new SyslogMessage('<134>1 2026-11-30T20:00:00Z host1 app - - - utc message');

      expect(msg.parseError).toBeNull();
      expect(msg.timestamp.toISOString()).toBe('2026-11-30T20:00:00.000Z');
      expect(msg.hostname).toBe('host1');
      expect(msg.message).toBe('utc message');
    });

    test('should convert offsets with minutes correctly', () => {
      const negative = new SyslogMessage('<134>1 2026-11-30T20:00:00.1-03:30 host1 app - - - msg');
      const positive = new SyslogMessage('<134>1 2026-11-30T20:00:00+05:45 host1 app - - - msg');

      expect(negative.timestamp.toISOString()).toBe('2026-11-30T23:30:00.100Z');
      expect(positive.timestamp.toISOString()).toBe('2026-11-30T14:15:00.000Z');
    });

    test('should keep fractions of any length', () => {
      const msg = new SyslogMessage('<134>1 2026-07-24T20:17:27.953000+01:00 host1 app - - - msg');

      expect(msg.timestamp.toISOString()).toBe('2026-07-24T19:17:27.953Z');
    });

    test('should skip structured data containing spaces and escaped characters', () => {
      const msg = new SyslogMessage(
        '<134>1 2026-11-30T20:00:00Z host1 app 12 ID47 [ex@1 a="1" b="x y"][b@2 c="q\\"] [z"] real message',
      );

      expect(msg.structuredData).toBe('[ex@1 a="1" b="x y"][b@2 c="q\\"] [z"]');
      expect(msg.message).toBe('real message');
    });

    test('should parse the RFC 5424 example with structured data and BOM', () => {
      const msg = new SyslogMessage(
        '<165>1 2003-10-11T22:14:15.003Z mymachine.example.com evntslog - ID47 [exampleSDID@32473 iut="3" eventSource="Application" eventID="1011"] ﻿An application event log entry...',
      );

      expect(msg.facilityName).toBe('LOCAL4');
      expect(msg.levelName).toBe('NOTICE');
      expect(msg.timestamp.toISOString()).toBe('2003-10-11T22:14:15.003Z');
      expect(msg.hostname).toBe('mymachine.example.com');
      expect(msg.tag).toBe('evntslog');
      expect(msg.message).toBe('An application event log entry...');
    });

    test('should preserve multiple spaces in the message', () => {
      const msg = new SyslogMessage('<134>1 2026-11-30T20:00:00Z host1 app - - - a  b   c');

      expect(msg.message).toBe('a  b   c');
    });

    test('should use reception time and sender address for NILVALUE fields', () => {
      const receptionTime = new Date('2026-12-01T00:00:00Z');
      const msg = new SyslogMessage('<134>1 - - - - - - nil fields', receptionTime, '10.0.0.9');

      expect(msg.parseError).toBeNull();
      expect(msg.timestamp).toBe(receptionTime);
      expect(msg.hostname).toBe('10.0.0.9');
      expect(msg.tag).toBeNull();
      expect(msg.message).toBe('nil fields');
    });

    test('should fall back for unterminated structured data', () => {
      const msg = new SyslogMessage('<134>1 2026-11-30T20:00:00Z host1 app - - [broken a="1" rest');

      expect(msg.parseError).not.toBeNull();
    });
  });

  describe('Phylax Extended Format Parsing', () => {
    test('should parse Phylax ISO 8601 format', () => {
      const msg = new SyslogMessage('<14>2024-07-24 10:30:45,123 server01 MyApp: Hello');

      expect(msg.priority).toBe(14);
      expect(msg.facility).toBe(1); // USER
      expect(msg.level).toBe(6); // INFO
      expect(msg.hostname).toBe('server01');
      expect(msg.tag).toBe('MyApp');
      expect(msg.message).toBe('Hello');
      expect(msg.timestamp.getFullYear()).toBe(2024);
      expect(msg.timestamp.getMonth()).toBe(6); // July (0-based)
      expect(msg.timestamp.getDate()).toBe(24);
    });

    test('should handle Phylax format without tag', () => {
      const msg = new SyslogMessage('<14>2024-07-24 10:30:45,123 server01 Raw message');

      expect(msg.hostname).toBe('server01');
      expect(msg.message).toBe('Raw message');
    });
  });

  describe('Fallback Parsing', () => {
    test('should fallback to raw message when parsing fails', () => {
      const msg = new SyslogMessage('Some raw message without priority');

      expect(msg.hostname).toBe('unknown');
      expect(msg.message).toBe('Some raw message without priority');
      expect(msg.facility).toBe(SyslogFacility.USER);
      expect(msg.level).toBe(SyslogLevel.INFO);
    });
  });

  describe('Line terminators and control characters', () => {
    test('should strip trailing newlines, carriage returns and NUL bytes', () => {
      for (const ending of ['\n', '\r\n', '\0', '\n\0', '\r\n\r\n']) {
        const msg = new SyslogMessage(`<14>Nov 30 21:00:00 server01 MyApp: Hello${ending}`);
        expect(msg.message).toBe('Hello');
      }
    });

    test('should strip trailing newlines from RFC 5424 messages', () => {
      const msg = new SyslogMessage('<134>1 2026-11-30T20:00:00Z host1 app - - - Hello\n');

      expect(msg.message).toBe('Hello');
    });

    test('should keep trailing spaces and tabs inside the message', () => {
      const msg = new SyslogMessage('<134>1 2026-11-30T20:00:00Z host1 app - - - a\tb\n');

      expect(msg.message).toBe('a\tb');
    });

    test('should write a multi-line message as a single escaped line', () => {
      const msg = new SyslogMessage('<14>Nov 30 21:00:00 server01 MyApp: line1\nline2\r\nline3');

      expect(msg.message).toBe('line1\nline2\r\nline3'); // parsed value unchanged
      for (const line of [msg.getFormattedLine(), msg.getExtendedFormattedLine()]) {
        expect(line).not.toMatch(/[\r\n]/);
        expect(line).toContain('line1#012line2#015#012line3');
      }
    });

    test('should escape other control characters but keep tabs', () => {
      const msg = new SyslogMessage('<14>Nov 30 21:00:00 server01 MyApp: a\x1bb\x7fc\td');

      expect(msg.getFormattedLine()).toContain('a#033b#177c\td');
    });

    test('should escape control characters in the fallback hostname path', () => {
      const msg = new SyslogMessage('raw\nmessage\n', new Date(), '10.0.0.1');

      expect(msg.message).toBe('raw\nmessage');
      expect(msg.getFormattedLine()).toMatch(/ 10\.0\.0\.1 raw#012message$/);
    });
  });

  describe('Formatting', () => {
    test('should format log line correctly', () => {
      const msg = new SyslogMessage('<14>Jul 24 10:30:45 server01 MyApp: Hello World');
      const formatted = msg.getFormattedLine();

      expect(formatted).toContain('server01');
      expect(formatted).toContain('MyApp');
      expect(formatted).toContain('Hello World');
    });

    test('should convert to JSON', () => {
      const msg = new SyslogMessage('<14>Jul 24 10:30:45 server01 MyApp: Hello');
      const json = msg.toJSON();

      expect(json.hostname).toBe('server01');
      expect(json.tag).toBe('MyApp');
      expect(json.message).toBe('Hello');
      expect(json.facilityName).toBe('USER');
      expect(json.levelName).toBe('INFO');
    });
  });

  describe('Facility and Level Names', () => {
    test('should map all facilities correctly', () => {
      expect(new SyslogMessage('<0>Jul 24 10:30:45 server01 test').facilityName).toBe('KERN');
      expect(new SyslogMessage('<14>Jul 24 10:30:45 server01 test').facilityName).toBe('USER'); // 14 = 1*8+6
      expect(new SyslogMessage('<128>Jul 24 10:30:45 server01 test').facilityName).toBe('LOCAL0');
    });

    test('should map all levels correctly', () => {
      expect(new SyslogMessage('<120>Jul 24 10:30:45 server01 test').levelName).toBe('EMERG');
      expect(new SyslogMessage('<126>Jul 24 10:30:45 server01 test').levelName).toBe('INFO');
      expect(new SyslogMessage('<127>Jul 24 10:30:45 server01 test').levelName).toBe('DEBUG');
    });
  });
});
