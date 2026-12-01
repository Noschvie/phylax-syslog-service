// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import { getLogger } from '../utils/logger.js';

const logger = getLogger('SyslogMessage');

// Syslog Facility enumeration (RFC 3164)
export const SyslogFacility = {
  KERN: 0,
  USER: 1,
  MAIL: 2,
  DAEMON: 3,
  AUTH: 4,
  SYSLOG: 5,
  LPR: 6,
  NEWS: 7,
  UUCP: 8,
  CRON: 9,
  LOCAL0: 16,
  LOCAL1: 17,
  LOCAL2: 18,
  LOCAL3: 19,
  LOCAL4: 20,
  LOCAL5: 21,
  LOCAL6: 22,
  LOCAL7: 23,
};

// Syslog Level enumeration (RFC 3164)
export const SyslogLevel = {
  EMERG: 0,
  ALERT: 1,
  CRIT: 2,
  ERR: 3,
  WARNING: 4,
  NOTICE: 5,
  INFO: 6,
  DEBUG: 7,
};

const FACILITY_NAMES = Object.entries(SyslogFacility).reduce((acc, [name, value]) => {
  acc[value] = name;
  return acc;
}, {});

const LEVEL_NAMES = Object.entries(SyslogLevel).reduce((acc, [name, value]) => {
  acc[value] = name;
  return acc;
}, {});

// All patterns that capture the message text use the "s" (dotAll) flag, so
// multi-line messages are not cut off at the first line break.

// Regex pattern for parsing syslog tag (usually in format "tag:" or "tag[pid]:")
const TAG_PATTERN = /^([^[\s:]+)(?:\[\d+])?:\s*(.*)$/s;

// Regex pattern for extracting priority value
const PRIORITY_PATTERN = /^<(\d+)>/;

/**
 * Format a Date object as a local time string (not UTC)
 * Format: YYYY-MM-DD HH:mm:ss.fff
 */
function formatLocalDateTime(date) {
  if (!date) return '';

  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  const hours = String(date.getHours()).padStart(2, '0');
  const minutes = String(date.getMinutes()).padStart(2, '0');
  const seconds = String(date.getSeconds()).padStart(2, '0');
  const millis = String(date.getMilliseconds()).padStart(3, '0');

  return `${year}-${month}-${day} ${hours}:${minutes}:${seconds}.${millis}`;
}

// Regex pattern for RFC 3164 timestamp (Mmm dd hh:mm:ss)
const RFC3164_TIMESTAMP_PATTERN = /^(\w{3})\s+(\d{1,2})\s+(\d{2}):(\d{2}):(\d{2})\s+(.+)/s;

// Regex pattern for hostname and message extraction
const HOSTNAME_PATTERN = /^(\S+)\s+(.*)$/s;

// Regex pattern for ISO 8601 timestamp (YYYY-MM-DD HH:mm:ss,fff)
const ISO8601_TIMESTAMP_PATTERN =
  /^(\d{4})-(\d{2})-(\d{2})\s+(\d{2}):(\d{2}):(\d{2}),(\d{3})\s+(.+)/s;

// RFC 5424 header: VERSION (1-2 digits) followed by a space
const RFC5424_VERSION_PATTERN = /^\s*\d{1,2} /;

// RFC 5424 / RFC 3339 timestamp, e.g. 2026-07-24T20:17:27.953000+01:00 or 2026-11-30T20:00:00Z
const RFC5424_TIMESTAMP_PATTERN =
  /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2})$/i;

// Line terminators and NUL bytes that many senders append to a datagram
const TRAILING_TERMINATORS = /[\r\n\0]+$/;

// Control characters that must not reach a log file line (everything below
// 0x20 except TAB, plus DEL). Escaped like rsyslog does: "#" + 3-digit octal.
// eslint-disable-next-line no-control-regex
const CONTROL_CHARACTERS = /[\x00-\x08\x0A-\x1F\x7F]/g;

/**
 * Escape control characters so that every message stays on a single line.
 * Example: "line1\nline2" -> "line1#012line2"
 */
function escapeControlCharacters(value) {
  if (!value) return value;
  return value.replace(
    CONTROL_CHARACTERS,
    (char) => `#${char.charCodeAt(0).toString(8).padStart(3, '0')}`,
  );
}

/**
 * Join the non-empty fields of a log line with single spaces
 */
function joinFields(fields) {
  return fields.filter((field) => field).join(' ');
}

// RFC 5424 NILVALUE and the optional byte order mark at the start of MSG
const NILVALUE = '-';
const UTF8_BOM = '\uFEFF';

/**
 * Parse RFC 3164 Syslog message
 * Format: <PRI>HEADER MSG
 * where PRI = Facility * 8 + Severity
 */
class SyslogMessage {
  constructor(rawMessage, receptionTime = new Date(), senderAddress = null) {
    // Strip trailing line terminators; embedded ones are escaped when formatting
    this.rawMessage = String(rawMessage).replace(TRAILING_TERMINATORS, '');
    this.receptionTime = receptionTime;
    this.senderAddress = senderAddress;
    this.timestamp = null;
    this.hostname = null;
    this.tag = null;
    this.message = null;
    this.priority = null;
    this.facility = null;
    this.level = null;
    this.facilityName = null;
    this.levelName = null;
    this.parseError = null;
    this.structuredData = null; // raw RFC 5424 STRUCTURED-DATA, if any
    this.format = null; // detected format: rfc5424, rfc3164, phylax or fallback

    this._parse();
  }

  _parse() {
    try {
      // Most specific format first, raw fallback last
      if (this._parseRfc5424()) {
        this.format = 'rfc5424';
      } else if (this._parseRfc3164()) {
        this.format = 'rfc3164';
      } else if (this._parsePhylaxFormat()) {
        this.format = 'phylax';
      } else {
        this._parseFallback();
      }
    } catch (error) {
      logger.warn({ err: error }, 'Error parsing syslog message');
      this._parseFallback();
    }
  }

  /**
   * Parse RFC 3164 format: <PRI>HEADER MSG
   * Timestamp format: Mmm dd hh:mm:ss (no year)
   */
  _parseRfc3164() {
    const priMatch = this.rawMessage.match(PRIORITY_PATTERN);
    if (!priMatch) return false;

    const priority = parseInt(priMatch[1], 10);
    const rest = this.rawMessage.substring(priMatch[0].length);

    // Extract priority components
    this.priority = priority;
    this.facility = Math.floor(priority / 8);
    this.level = priority % 8;
    this.facilityName = FACILITY_NAMES[this.facility] || 'UNKNOWN';
    this.levelName = LEVEL_NAMES[this.level] || 'UNKNOWN';

    // Parse timestamp (Mmm dd hh:mm:ss)
    const dateMatch = rest.match(RFC3164_TIMESTAMP_PATTERN);
    if (!dateMatch) return false;

    const [, month, day, hour, minute, second, remaining] = dateMatch;
    const monthIndex = this._getMonthIndex(month);
    if (monthIndex === -1) return false;

    // RFC 3164 has no year: take the year that puts the time stamp closest
    // to the reception time. A sender clock running a few seconds ahead stays
    // in the current year; "Dec 31 23:59" received on 1 January belongs to
    // the previous year, "Jan 1 00:00" received on 31 December to the next.
    const now = new Date(this.receptionTime);
    const year = now.getFullYear();
    let date = null;
    for (const candidateYear of [year - 1, year, year + 1]) {
      const candidate = new Date(
        candidateYear,
        monthIndex,
        parseInt(day, 10),
        parseInt(hour, 10),
        parseInt(minute, 10),
        parseInt(second, 10),
      );
      if (date === null || Math.abs(candidate - now) < Math.abs(date - now)) {
        date = candidate;
      }
    }

    this.timestamp = date;

    // Parse hostname and message
    const hostnameMatch = remaining.match(HOSTNAME_PATTERN);
    if (!hostnameMatch) {
      const [firstWord] = remaining.split(/\s+/);
      this.hostname = firstWord || this.senderAddress || 'unknown';
      this.message = remaining;
      return true;
    }

    const [, hostname, messageWithTag] = hostnameMatch;
    this.hostname = hostname || this.senderAddress || 'unknown';

    // Parse tag (usually in format "tag:" or "tag[pid]:")
    const tagMatch = messageWithTag.match(TAG_PATTERN);
    if (tagMatch) {
      const [, tag, message] = tagMatch;
      this.tag = tag;
      this.message = message;
    } else {
      this.tag = null;
      this.message = messageWithTag;
    }

    return true;
  }

  /**
   * Parse RFC 5424 format:
   * <PRI>VERSION SP TIMESTAMP SP HOSTNAME SP APP-NAME SP PROCID SP MSGID SP STRUCTURED-DATA [SP MSG]
   * Example: <134>1 2026-07-24T20:17:27.953+01:00 tasmota-9FBF00-7936 tasmota - - - MQT: ...
   *
   * "-" is the NILVALUE for every header field and for STRUCTURED-DATA.
   * Lenient: a missing STRUCTURED-DATA field is accepted (the message follows MSGID directly).
   */
  _parseRfc5424() {
    const priMatch = this.rawMessage.match(PRIORITY_PATTERN);
    if (!priMatch) return false;

    const header = this.rawMessage.substring(priMatch[0].length);
    const versionMatch = header.match(RFC5424_VERSION_PATTERN);
    if (!versionMatch) return false;

    const reader = { text: header, pos: versionMatch[0].length };

    // TIMESTAMP: full RFC 3339 date-time with "Z" or a numeric offset, or "-"
    const timestampToken = this._readToken(reader);
    let timestamp;
    if (timestampToken === NILVALUE) {
      timestamp = this.receptionTime;
    } else {
      if (!RFC5424_TIMESTAMP_PATTERN.test(timestampToken)) return false;
      // Date parses offsets ("+01:00", "-03:30", "Z") and fractions of any length
      timestamp = new Date(timestampToken);
      if (Number.isNaN(timestamp.getTime())) return false;
    }

    const hostname = this._readToken(reader);
    if (!hostname) return false;
    const appName = this._readToken(reader);
    this._readToken(reader); // PROCID
    this._readToken(reader); // MSGID

    // STRUCTURED-DATA: "-" or one or more [SD-ID param="value" ...] elements.
    // Values may contain spaces and the escaped characters \" \\ \]
    let structuredData = null;
    this._skipSpaces(reader);
    const afterField = reader.text[reader.pos + 1];
    if (reader.text[reader.pos] === NILVALUE && (afterField === undefined || afterField === ' ')) {
      reader.pos += 1;
    } else if (reader.text[reader.pos] === '[') {
      const sdEnd = this._findStructuredDataEnd(reader.text, reader.pos);
      if (sdEnd === -1) return false;
      structuredData = reader.text.substring(reader.pos, sdEnd);
      reader.pos = sdEnd;
    }

    // MSG: everything after the single separating space, unchanged
    if (reader.text[reader.pos] === ' ') reader.pos += 1;
    let message = reader.text.substring(reader.pos);
    if (message.startsWith(UTF8_BOM)) message = message.substring(UTF8_BOM.length);

    this._setPriority(parseInt(priMatch[1], 10));
    this.timestamp = timestamp;
    this.hostname = hostname !== NILVALUE ? hostname : this.senderAddress || 'unknown';
    this.tag = appName && appName !== NILVALUE ? appName : null;
    this.structuredData = structuredData;
    this.message = message;

    return true;
  }

  /**
   * Read the next space-delimited token (skipping leading spaces)
   */
  _readToken(reader) {
    this._skipSpaces(reader);
    const start = reader.pos;
    while (reader.pos < reader.text.length && reader.text[reader.pos] !== ' ') {
      reader.pos += 1;
    }
    return reader.text.substring(start, reader.pos);
  }

  _skipSpaces(reader) {
    while (reader.text[reader.pos] === ' ') {
      reader.pos += 1;
    }
  }

  /**
   * Find the end of a STRUCTURED-DATA block starting at `start` (which must be "[").
   * Returns the index after the last "]" or -1 if the block is not terminated.
   */
  _findStructuredDataEnd(text, start) {
    let pos = start;
    while (text[pos] === '[') {
      pos += 1;
      let inValue = false;
      for (;;) {
        if (pos >= text.length) return -1;
        const char = text[pos];
        if (inValue) {
          if (char === '\\') {
            pos += 2; // escaped character inside a quoted value
            continue;
          }
          if (char === '"') inValue = false;
        } else if (char === '"') {
          inValue = true;
        } else if (char === ']') {
          pos += 1;
          break;
        }
        pos += 1;
      }
    }
    return pos;
  }

  /**
   * Set priority and the derived facility/level fields
   */
  _setPriority(priority) {
    this.priority = priority;
    this.facility = Math.floor(priority / 8);
    this.level = priority % 8;
    this.facilityName = FACILITY_NAMES[this.facility] || 'UNKNOWN';
    this.levelName = LEVEL_NAMES[this.level] || 'UNKNOWN';
  }

  /**
   * Parse Phylax extended format with ISO 8601 timestamp
   * Format: <PRI>YYYY-MM-DD HH:mm:ss,fff HOSTNAME TAG MESSAGE
   */
  _parsePhylaxFormat() {
    const priMatch = this.rawMessage.match(PRIORITY_PATTERN);
    if (!priMatch) return false;

    const priority = parseInt(priMatch[1], 10);
    const rest = this.rawMessage.substring(priMatch[0].length);

    // Parse ISO 8601 timestamp: 2024-07-24 10:30:45,123
    const isoMatch = rest.match(ISO8601_TIMESTAMP_PATTERN);
    if (!isoMatch) return false;

    const [, year, month, day, hour, minute, second, millis, remaining] = isoMatch;

    this.priority = priority;
    this.facility = Math.floor(priority / 8);
    this.level = priority % 8;
    this.facilityName = FACILITY_NAMES[this.facility] || 'UNKNOWN';
    this.levelName = LEVEL_NAMES[this.level] || 'UNKNOWN';

    this.timestamp = new Date(
      parseInt(year, 10),
      parseInt(month, 10) - 1,
      parseInt(day, 10),
      parseInt(hour, 10),
      parseInt(minute, 10),
      parseInt(second, 10),
      parseInt(millis, 10),
    );

    // Parse hostname and message
    const hostnameMatch = remaining.match(HOSTNAME_PATTERN);
    if (!hostnameMatch) {
      const [firstWord] = remaining.split(/\s+/);
      this.hostname = firstWord || this.senderAddress || 'unknown';
      this.message = remaining;
      return true;
    }

    const [, hostname, messageWithTag] = hostnameMatch;
    this.hostname = hostname || this.senderAddress || 'unknown';

    // Parse tag
    const tagMatch = messageWithTag.match(TAG_PATTERN);
    if (tagMatch) {
      const [, tag, message] = tagMatch;
      this.tag = tag;
      this.message = message;
    } else {
      this.tag = null;
      this.message = messageWithTag;
    }

    return true;
  }

  /**
   * Fallback: treat the entire message as raw
   */
  _parseFallback() {
    this.hostname = this.senderAddress || 'unknown';
    this.message = this.rawMessage;
    this.tag = null;
    this.timestamp = this.receptionTime;
    this.priority = SyslogFacility.USER * 8 + SyslogLevel.INFO;
    this.facility = SyslogFacility.USER;
    this.level = SyslogLevel.INFO;
    this.facilityName = 'USER';
    this.levelName = 'INFO';
    this.parseError = 'Could not parse message, using fallback';
    this.format = 'fallback';
  }

  /**
   * Helper to get month index from month name (0-11)
   */
  _getMonthIndex(monthName) {
    const months = [
      'Jan',
      'Feb',
      'Mar',
      'Apr',
      'May',
      'Jun',
      'Jul',
      'Aug',
      'Sep',
      'Oct',
      'Nov',
      'Dec',
    ];
    return months.indexOf(monthName);
  }

  /**
   * Get a formatted log line (for writing to file)
   * Format: TIMESTAMP HOSTNAME [TAG] MESSAGE (using local time, not UTC)
   * Control characters are escaped (#ooo), so the result is always a single line.
   */
  getFormattedLine() {
    const timestamp = this.timestamp
      ? formatLocalDateTime(this.timestamp)
      : formatLocalDateTime(new Date(this.receptionTime));

    const tag = this.tag ? `[${escapeControlCharacters(this.tag)}]` : '';
    const hostname = escapeControlCharacters(this.hostname);
    const message = escapeControlCharacters(this.message);
    return joinFields([timestamp, hostname, tag, message]);
  }

  /**
   * Get an extended formatted log line with reception time and sender address
   * Format: RECEPTION_TIME SENDER_ADDRESS TIMESTAMP HOSTNAME [TAG] MESSAGE (using local time, not UTC)
   * Useful for debugging message routing and delays
   */
  getExtendedFormattedLine() {
    const receptionTimestamp =
      this.receptionTime instanceof Date
        ? formatLocalDateTime(this.receptionTime)
        : formatLocalDateTime(new Date(this.receptionTime));

    const messageTimestamp = this.timestamp
      ? formatLocalDateTime(this.timestamp)
      : receptionTimestamp;

    const senderAddr = this.senderAddress || '-';
    const tag = this.tag ? `[${escapeControlCharacters(this.tag)}]` : '';
    const hostname = escapeControlCharacters(this.hostname);
    const message = escapeControlCharacters(this.message);

    return joinFields([receptionTimestamp, senderAddr, messageTimestamp, hostname, tag, message]);
  }

  /**
   * Get a JSON representation
   */
  toJSON() {
    return {
      timestamp: this.timestamp?.toISOString(),
      receptionTime:
        this.receptionTime instanceof Date ? this.receptionTime.toISOString() : this.receptionTime,
      hostname: this.hostname,
      tag: this.tag,
      message: this.message,
      priority: this.priority,
      facility: this.facility,
      facilityName: this.facilityName,
      level: this.level,
      levelName: this.levelName,
      parseError: this.parseError,
    };
  }
}

export default SyslogMessage;
