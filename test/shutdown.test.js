// SPDX-FileCopyrightText: 2026 Norbert
// SPDX-License-Identifier: AGPL-3.0-or-later

import { spawn } from 'child_process';
import fs from 'fs';
import os from 'os';
import path from 'path';
import { fileURLToPath } from 'url';

// Starts the real service (src/index.js) in a child process and checks how it
// stops: exit code, single shutdown, flushed messages.

const projectRoot = path.join(path.dirname(fileURLToPath(import.meta.url)), '..');
const entryPoint = path.join(projectRoot, 'src/index.js');

const startService = ({ preload } = {}) => {
  const workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-shutdown-'));
  const env = { ...process.env };
  delete env.NODE_OPTIONS; // no Jest VM flags in the child
  Object.assign(env, {
    NODE_ENV: 'production',
    LOG_LEVEL: 'info',
    SYSLOG_PORT: String(20000 + Math.floor(Math.random() * 20000)),
    SYSLOG_LOG_DIR: workDir,
    SYSLOG_FLUSH_INTERVAL: '60000', // only the shutdown flushes
  });

  const args = preload ? ['--import', `data:text/javascript,${preload}`, entryPoint] : [entryPoint];
  const child = spawn(process.execPath, args, { cwd: workDir, env });

  let output = '';
  child.stdout.on('data', (chunk) => {
    output += chunk;
  });
  child.stderr.on('data', (chunk) => {
    output += chunk;
  });

  const exited = new Promise((resolve) => {
    child.on('exit', (code) => resolve(code));
  });

  const waitFor = async(text, timeoutMs = 10000) => {
    const start = Date.now();
    while (!output.includes(text)) {
      if (Date.now() - start > timeoutMs) {
        throw new Error(`Timeout waiting for "${text}". Output:\n${output}`);
      }
      // eslint-disable-next-line no-await-in-loop
      await new Promise((resolve) => setTimeout(resolve, 20));
    }
  };

  return {
    child,
    workDir,
    env,
    exited,
    waitFor,
    getOutput: () => output,
    cleanup: () => fs.rmSync(workDir, { recursive: true, force: true }),
  };
};

const count = (text, part) => text.split(part).length - 1;

describe('Service shutdown', () => {
  test('SIGTERM stops with exit code 0', async() => {
    const service = startService();
    try {
      await service.waitFor('Application fully started');
      service.child.kill('SIGTERM');

      expect(await service.exited).toBe(0);
      expect(count(service.getOutput(), 'Application shutdown complete')).toBe(1);
    } finally {
      service.cleanup();
    }
  });

  test('a second signal during shutdown does not start a second shutdown', async() => {
    const service = startService();
    try {
      await service.waitFor('Application fully started');
      service.child.kill('SIGTERM');
      service.child.kill('SIGINT');

      expect(await service.exited).toBe(0);
      const output = service.getOutput();
      expect(count(output, 'starting graceful shutdown')).toBe(1);
      expect(count(output, 'Application shutdown complete')).toBe(1);
      expect(output).toContain('Shutdown already in progress');
    } finally {
      service.cleanup();
    }
  });

  test('an uncaught exception exits with code 1', async() => {
    const service = startService({
      preload: 'setTimeout(() => { throw new Error("boom"); }, 1000);',
    });
    try {
      expect(await service.exited).toBe(1);
      expect(service.getOutput()).toContain('Uncaught exception');
      expect(service.getOutput()).toContain('Application shutdown complete');
    } finally {
      service.cleanup();
    }
  });

  test('an unhandled rejection exits with code 1', async() => {
    const service = startService({
      preload: 'setTimeout(() => { Promise.reject(new Error("boom")); }, 1000);',
    });
    try {
      expect(await service.exited).toBe(1);
      expect(service.getOutput()).toContain('Unhandled rejection');
    } finally {
      service.cleanup();
    }
  });

  test('buffered messages are written on shutdown', async() => {
    const service = startService();
    try {
      await service.waitFor('Application fully started');

      const { default: dgram } = await import('dgram');
      const socket = dgram.createSocket('udp4');
      await new Promise((resolve) => {
        socket.send(
          '<14>Nov 30 21:00:00 shutdownhost app: before shutdown',
          Number(service.env.SYSLOG_PORT),
          '127.0.0.1',
          resolve,
        );
      });
      socket.close();
      await service.waitFor('Created logger for: shutdownhost');

      service.child.kill('SIGTERM');
      expect(await service.exited).toBe(0);

      const content = fs.readFileSync(path.join(service.workDir, 'shutdownhost.log'), 'utf-8');
      expect(content).toContain('before shutdown');
    } finally {
      service.cleanup();
    }
  });
});
