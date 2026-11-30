// SPDX-FileCopyrightText: 2026 Norbert
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import os from 'os';
import path from 'path';
import SyslogManager, { OVERFLOW_LOGGER_NAME } from '../src/syslog/syslogManager.js';
import SyslogMessage from '../src/syslog/syslogMessage.js';

const message = (hostname, text = 'hello') =>
  new SyslogMessage(`<14>Nov 30 21:00:00 ${hostname} app: ${text}`, new Date());

const readLines = (filePath) =>
  fs
    .readFileSync(filePath, 'utf-8')
    .split('\n')
    .filter((line) => line.length > 0);

describe('SyslogManager logger management', () => {
  let logDir;
  let manager;

  const createManager = (overrides = {}) =>
    new SyslogManager({
      syslogLogDir: logDir,
      syslogPort: 5514,
      syslogFileSizeLimit: 10 * 1024 * 1024,
      syslogLogFormat: 'standard',
      syslogLogRetentionDays: 0,
      syslogMaxLoggers: 1000,
      syslogLoggerIdleTimeout: 3600000,
      ...overrides,
    });

  beforeEach(() => {
    logDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-manager-'));
  });

  afterEach(async() => {
    if (manager) {
      await manager.logZipper.stop();
      manager = null;
    }
    fs.rmSync(logDir, { recursive: true, force: true });
  });

  test('routes new hosts to the overflow file when the limit is reached', async() => {
    manager = createManager({ syslogMaxLoggers: 2 });

    ['host1', 'host2', 'host3', 'host4', 'host1'].forEach((host) =>
      manager._onSyslogMessage(message(host)),
    );
    await manager.periodicFlush();

    expect(Array.from(manager.loggers.keys())).toEqual(['host1', 'host2']);
    expect(readLines(path.join(logDir, 'host1.log'))).toHaveLength(2);
    expect(fs.existsSync(path.join(logDir, 'host3.log'))).toBe(false);

    // Nothing is lost: the overflow file keeps the hostname in every line
    const overflow = readLines(path.join(logDir, `${OVERFLOW_LOGGER_NAME}.log`));
    expect(overflow).toEqual([
      expect.stringContaining(' host3 '),
      expect.stringContaining(' host4 '),
    ]);
    expect(manager.getStatus().loggerLimit).toEqual({ active: 2, max: 2, overflowMessages: 2 });
  });

  test('releases idle loggers after a flush and frees their slot', async() => {
    manager = createManager({ syslogMaxLoggers: 2, syslogLoggerIdleTimeout: 1000 });

    manager._onSyslogMessage(message('host1', 'first'));
    manager._onSyslogMessage(message('host2'));
    manager.loggers.get('host1').lastActivityAt = Date.now() - 5000;
    await manager.periodicFlush();

    expect(Array.from(manager.loggers.keys())).toEqual(['host2']);

    // A new host gets the free slot, the released host gets a new logger for its file
    manager._onSyslogMessage(message('host3'));
    await manager.periodicFlush();
    expect(Array.from(manager.loggers.keys())).toEqual(['host2', 'host3']);
    expect(manager.overflowLogger).toBeNull();
    expect(readLines(path.join(logDir, 'host1.log'))).toEqual([
      expect.stringMatching(/first$/),
    ]);
  });

  test('keeps loggers with unflushed messages even when idle', () => {
    manager = createManager({ syslogLoggerIdleTimeout: 1000 });

    manager._onSyslogMessage(message('host1'));
    manager.loggers.get('host1').lastActivityAt = Date.now() - 5000;

    expect(manager._releaseIdleLoggers()).toEqual([]);
    expect(manager.loggers.has('host1')).toBe(true);
  });

  test('never releases loggers when the idle timeout is 0', async() => {
    manager = createManager({ syslogLoggerIdleTimeout: 0 });

    manager._onSyslogMessage(message('host1'));
    manager.loggers.get('host1').lastActivityAt = 0;
    await manager.periodicFlush();

    expect(manager.loggers.has('host1')).toBe(true);
  });

  test('uses one logger per file name for hostnames that sanitize to the same name', async() => {
    manager = createManager();

    manager._onSyslogMessage(new SyslogMessage('raw a', new Date(), 'a/b'));
    manager._onSyslogMessage(new SyslogMessage('raw b', new Date(), 'a_b'));
    await manager.periodicFlush();

    expect(Array.from(manager.loggers.keys())).toEqual(['a_b']);
    expect(readLines(path.join(logDir, 'a_b.log'))).toHaveLength(2);
  });
});
