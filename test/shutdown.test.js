// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import path from 'path';
import { startService } from './helpers/service.js';

// Starts the real service (src/index.js) in a child process and checks how it
// stops: exit code, single shutdown, flushed messages.

const count = (text, part) => text.split(part).length - 1;

describe('Service shutdown', () => {
  test('SIGTERM stops with exit code 0', async () => {
    const service = startService();
    try {
      await service.waitFor('Application fully started');
      service.child.kill('SIGTERM');

      expect(await service.exited).toBe(0);
      expect(count(service.getOutput(), 'Application shutdown complete')).toBe(1);
    } finally {
      await service.cleanup();
    }
  });

  test('a second signal during shutdown does not start a second shutdown', async () => {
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
      await service.cleanup();
    }
  });

  test('an uncaught exception exits with code 1', async () => {
    const service = startService({
      preload: 'setTimeout(() => { throw new Error("boom"); }, 1000);',
    });
    try {
      expect(await service.exited).toBe(1);
      expect(service.getOutput()).toContain('Uncaught exception');
      expect(service.getOutput()).toContain('Application shutdown complete');
    } finally {
      await service.cleanup();
    }
  });

  test('an unhandled rejection exits with code 1', async () => {
    const service = startService({
      preload: 'setTimeout(() => { Promise.reject(new Error("boom")); }, 1000);',
    });
    try {
      expect(await service.exited).toBe(1);
      expect(service.getOutput()).toContain('Unhandled rejection');
    } finally {
      await service.cleanup();
    }
  });

  test('buffered messages are written on shutdown', async () => {
    const service = startService();
    try {
      await service.waitFor('Application fully started');

      await service.sendSyslog('<14>Nov 30 21:00:00 shutdownhost app: before shutdown');
      await service.waitFor('Created logger for: shutdownhost');

      service.child.kill('SIGTERM');
      expect(await service.exited).toBe(0);

      const content = fs.readFileSync(path.join(service.workDir, 'shutdownhost.log'), 'utf-8');
      expect(content).toContain('before shutdown');
    } finally {
      await service.cleanup();
    }
  });
});
