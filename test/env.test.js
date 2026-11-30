// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import { execFileSync } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { fileURLToPath, pathToFileURL } from 'url';

// logger.js and config.js read process.env at import time, so each case runs
// in a fresh Node.js process with its own working directory and environment.

const projectRoot = path.join(path.dirname(fileURLToPath(import.meta.url)), '..');
const moduleUrl = (relative) => pathToFileURL(path.join(projectRoot, relative)).href;

const cleanEnv = () => {
  const env = { ...process.env };
  ['LOG_LEVEL', 'NODE_ENV', 'SYSLOG_LOG_DIR', 'SYSLOG_PORT'].forEach((key) => delete env[key]);
  return env;
};

const runInDir = (cwd, script, env = cleanEnv()) =>
  execFileSync(process.execPath, ['--input-type=module', '-e', script], {
    cwd,
    env,
    encoding: 'utf-8',
  });

describe('.env loading', () => {
  let workDir;

  beforeEach(() => {
    workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-env-'));
  });

  afterEach(() => {
    fs.rmSync(workDir, { recursive: true, force: true });
  });

  test('LOG_LEVEL from .env is applied to the service logger', () => {
    fs.writeFileSync(path.join(workDir, '.env'), 'LOG_LEVEL=debug\n');

    const output = runInDir(
      workDir,
      `const { default: logger } = await import('${moduleUrl('src/utils/logger.js')}');
       process.stdout.write('LEVEL=' + logger.level);`,
    );

    expect(output).toContain('LEVEL=debug');
  });

  test('real environment variables take precedence over .env', () => {
    fs.writeFileSync(path.join(workDir, '.env'), 'LOG_LEVEL=debug\n');

    const output = runInDir(
      workDir,
      `const { default: logger } = await import('${moduleUrl('src/utils/logger.js')}');
       process.stdout.write('LEVEL=' + logger.level);`,
      { ...cleanEnv(), LOG_LEVEL: 'warn' },
    );

    expect(output).toContain('LEVEL=warn');
  });

  test('loading .env prints no dotenv banner', () => {
    fs.writeFileSync(path.join(workDir, '.env'), 'LOG_LEVEL=warn\n');

    const output = runInDir(workDir, `await import('${moduleUrl('src/utils/env.js')}');`);

    expect(output).toBe('');
  });
});

describe('default log directory', () => {
  test('is the logs/ directory inside the project when SYSLOG_LOG_DIR is not set', () => {
    const workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-env-'));
    try {
      const output = runInDir(
        workDir,
        `const { default: config } = await import('${moduleUrl('src/config.js')}');
         process.stdout.write('\\nDIR=' + config.syslogLogDir);`,
        { ...cleanEnv(), LOG_LEVEL: 'silent' },
      );

      const dir = output.match(/DIR=(.*)$/m)[1];
      expect(path.resolve(dir)).toBe(path.join(projectRoot, 'logs'));
    } finally {
      fs.rmSync(workDir, { recursive: true, force: true });
    }
  });
});

describe('SYSLOG_LOG_RETENTION_DAYS validation', () => {
  let workDir;

  beforeEach(() => {
    workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-env-'));
  });

  afterEach(() => {
    fs.rmSync(workDir, { recursive: true, force: true });
  });

  const loadRetentionDays = (value) =>
    runInDir(
      workDir,
      `const { default: config } = await import('${moduleUrl('src/config.js')}');
       process.stdout.write('\\nDAYS=' + config.syslogLogRetentionDays);`,
      {
        ...cleanEnv(),
        LOG_LEVEL: 'silent',
        SYSLOG_LOG_DIR: workDir,
        SYSLOG_LOG_RETENTION_DAYS: value,
      },
    );

  test('accepts 0 to disable retention', () => {
    expect(loadRetentionDays('0')).toContain('DAYS=0');
  });

  test('rejects negative values', () => {
    expect(() => loadRetentionDays('-1')).toThrow(/SYSLOG_LOG_RETENTION_DAYS must be >= 0/);
  });
});

describe('Logger limit validation', () => {
  let workDir;

  beforeEach(() => {
    workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-env-'));
  });

  afterEach(() => {
    fs.rmSync(workDir, { recursive: true, force: true });
  });

  const loadConfig = (vars) =>
    runInDir(
      workDir,
      `const { default: config } = await import('${moduleUrl('src/config.js')}');
       process.stdout.write('\\nLIMITS=' + config.syslogMaxLoggers + '/' + config.syslogLoggerIdleTimeout);`,
      { ...cleanEnv(), LOG_LEVEL: 'silent', SYSLOG_LOG_DIR: workDir, ...vars },
    );

  test('uses 1000 loggers and 1 hour idle timeout by default', () => {
    expect(loadConfig({})).toContain('LIMITS=1000/3600000');
  });

  test('accepts an idle timeout of 0 (never release)', () => {
    expect(loadConfig({ SYSLOG_LOGGER_IDLE_TIMEOUT: '0' })).toContain('LIMITS=1000/0');
  });

  test('rejects a logger limit of 0', () => {
    expect(() => loadConfig({ SYSLOG_MAX_LOGGERS: '0' })).toThrow(/SYSLOG_MAX_LOGGERS must be > 0/);
  });
});
