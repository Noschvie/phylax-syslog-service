// SPDX-FileCopyrightText: 2026 Norbert
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import os from 'os';
import path from 'path';
import SyslogLogger from '../src/syslog/syslogLogger.js';
import SyslogMessage from '../src/syslog/syslogMessage.js';

const makeMessage = (i) => new SyslogMessage(`<14>Nov 30 21:00:00 host1 app: msg ${i}`, new Date());

const readLines = (filePath) =>
  fs
    .readFileSync(filePath, 'utf-8')
    .split('\n')
    .filter((line) => line.length > 0);

describe('SyslogLogger', () => {
  let logDir;
  let config;

  beforeEach(() => {
    logDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-logger-'));
    config = {
      syslogLogDir: logDir,
      syslogFileSizeLimit: 10 * 1024 * 1024,
      syslogLogFormat: 'standard',
    };
  });

  afterEach(() => {
    fs.rmSync(logDir, { recursive: true, force: true });
  });

  test('does not lose messages that arrive while a flush is writing', async () => {
    const logger = new SyslogLogger(config, 'host1');

    for (let i = 0; i < 100; i += 1) logger.log(makeMessage(i));
    const pending = logger.flush();
    for (let i = 100; i < 200; i += 1) logger.log(makeMessage(i));
    await pending;
    await logger.flush();

    const lines = readLines(path.join(logDir, 'host1.log'));
    expect(lines).toHaveLength(200);
    expect(lines[0]).toMatch(/msg 0$/);
    expect(lines[199]).toMatch(/msg 199$/);
  });

  test('stop() waits for all pending writes', async () => {
    const logger = new SyslogLogger(config, 'host1');
    for (let i = 0; i < 50; i += 1) logger.log(makeMessage(i));
    logger.flush();
    for (let i = 50; i < 60; i += 1) logger.log(makeMessage(i));

    await logger.stop();

    expect(readLines(path.join(logDir, 'host1.log'))).toHaveLength(60);
  });

  test('daily rotation names the file after the day its messages belong to', async () => {
    const rotated = [];
    const logger = new SyslogLogger(config, 'host1', (filePath) => rotated.push(filePath));
    logger.lastRotationDate = '2026-11-30';
    logger._getCurrentDate = () => '2026-11-30';

    for (let i = 0; i < 3; i += 1) logger.log(makeMessage(i));
    await logger.flush();

    // Midnight passes, first message of the new day triggers rotation
    logger._getCurrentDate = () => '2026-12-01';
    logger.log(makeMessage(3));
    await logger.flush();

    const previousDayFile = path.join(logDir, 'host1.2026-11-30.log');
    expect(rotated).toEqual([previousDayFile]);
    expect(readLines(previousDayFile)).toHaveLength(3);
    expect(readLines(path.join(logDir, 'host1.log'))).toEqual([
      expect.stringMatching(/msg 3$/),
    ]);
  });

  test('messages buffered before midnight stay in the previous day file', async () => {
    const logger = new SyslogLogger(config, 'host1');
    logger.lastRotationDate = '2026-11-30';
    logger._getCurrentDate = () => '2026-11-30';

    // Not flushed yet when the day changes
    for (let i = 0; i < 3; i += 1) logger.log(makeMessage(i));
    logger._getCurrentDate = () => '2026-12-01';
    logger.log(makeMessage(3));
    await logger.flush();

    expect(readLines(path.join(logDir, 'host1.2026-11-30.log'))).toHaveLength(3);
    expect(readLines(path.join(logDir, 'host1.log'))).toHaveLength(1);
  });

  test('repeated size rotations on the same day do not overwrite each other', async () => {
    config.syslogFileSizeLimit = 500;
    const rotated = [];
    const logger = new SyslogLogger(config, 'host1', (filePath) => rotated.push(filePath));
    logger._getCurrentDate = () => '2026-11-30';
    logger.lastRotationDate = '2026-11-30';

    // An archive from an earlier rotation today already exists
    fs.writeFileSync(path.join(logDir, 'host1.2026-11-30.log.zip'), 'zip');

    const total = 40;
    for (let i = 0; i < total; i += 1) {
      logger.log(makeMessage(i));
      // eslint-disable-next-line no-await-in-loop
      await logger.flush();
    }

    expect(rotated.length).toBeGreaterThanOrEqual(2);
    expect(new Set(rotated).size).toBe(rotated.length);
    expect(rotated).not.toContain(path.join(logDir, 'host1.2026-11-30.log'));
    expect(rotated[0]).toBe(path.join(logDir, 'host1.2026-11-30.1.log'));

    // Every message is in exactly one file
    const allLines = [...rotated, path.join(logDir, 'host1.log')].flatMap(readLines);
    expect(allLines).toHaveLength(total);
  });

  test('rotates a reopened file under the day it was last written', async () => {
    const filePath = path.join(logDir, 'host1.log');
    fs.writeFileSync(filePath, 'line from yesterday\n');
    const yesterday = new Date();
    yesterday.setDate(yesterday.getDate() - 1);
    fs.utimesSync(filePath, yesterday, yesterday);

    // e.g. after a restart or after an idle logger was released
    const rotated = [];
    const logger = new SyslogLogger(config, 'host1', (rotatedPath) => rotated.push(rotatedPath));
    logger.log(makeMessage(1));
    await logger.flush();

    const yesterdayFile = path.join(logDir, `host1.${logger._formatDate(yesterday)}.log`);
    expect(rotated).toEqual([yesterdayFile]);
    expect(readLines(yesterdayFile)).toEqual(['line from yesterday']);
    expect(readLines(filePath)).toEqual([expect.stringMatching(/msg 1$/)]);
  });

  test('does not rotate a reopened file that was written today', async () => {
    fs.writeFileSync(path.join(logDir, 'host1.log'), 'line from today\n');

    const rotated = [];
    const logger = new SyslogLogger(config, 'host1', (rotatedPath) => rotated.push(rotatedPath));
    logger.log(makeMessage(1));
    await logger.flush();

    expect(rotated).toEqual([]);
    expect(readLines(path.join(logDir, 'host1.log'))).toHaveLength(2);
  });

  test('picks up the size of an existing file after a restart', () => {
    const filePath = path.join(logDir, 'host1.log');
    fs.writeFileSync(filePath, 'x'.repeat(1234));

    const logger = new SyslogLogger(config, 'host1');

    expect(logger.getStatus().fileSize).toBe(1234);
  });
});
