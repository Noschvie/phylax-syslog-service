// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import { spawn } from 'child_process';
import dgram from 'dgram';
import fs from 'fs';
import http from 'http';
import os from 'os';
import path from 'path';
import { fileURLToPath } from 'url';

// Starts the real service in a child process with random ports
// and a temporary log directory.
//
// Runs the binary from PHYLAX_SERVICE_COMMAND (relative paths are resolved
// against the project root), by default service/phylax-syslog-service, which
// `npm run test:contract` builds first.

const projectRoot = path.join(path.dirname(fileURLToPath(import.meta.url)), '../..');
const defaultBinary =
  process.platform === 'win32'
    ? 'service/phylax-syslog-service.exe'
    : 'service/phylax-syslog-service';

const randomPort = () => String(20000 + Math.floor(Math.random() * 20000));

export const startService = ({ env: extraEnv = {} } = {}) => {
  const workDir = fs.mkdtempSync(path.join(os.tmpdir(), 'phylax-service-'));
  const env = { ...process.env };
  delete env.NODE_OPTIONS; // no Jest VM flags in the child
  Object.assign(
    env,
    {
      LOG_FORMAT: 'json',
      LOG_LEVEL: 'info',
      SYSLOG_PORT: randomPort(),
      HEALTH_PORT: randomPort(),
      SYSLOG_LOG_DIR: workDir,
      SYSLOG_FLUSH_INTERVAL: '100', // Fast flush for responsive file I/O in tests
    },
    extraEnv,
  );

  // The child runs in workDir, so resolve the command here
  const command = path.resolve(projectRoot, process.env.PHYLAX_SERVICE_COMMAND || defaultBinary);
  if (!fs.existsSync(command)) {
    throw new Error(
      `Service binary ${command} not found: build it with ` +
        '`cd service && go build -o phylax-syslog-service ./cmd/phylax-syslog-service` ' +
        'or run `npm run test:contract`',
    );
  }

  const child = spawn(command, [], { cwd: workDir, env });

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

  const waitFor = async (text, timeoutMs = 10000) => {
    const start = Date.now();
    while (!output.includes(text)) {
      if (Date.now() - start > timeoutMs) {
        throw new Error(`Timeout waiting for "${text}". Output:\n${output}`);
      }
      await new Promise((resolve) => setTimeout(resolve, 20));
    }
  };

  const sendSyslog = (message) =>
    new Promise((resolve, reject) => {
      const socket = dgram.createSocket('udp4');
      socket.send(message, Number(env.SYSLOG_PORT), '127.0.0.1', (error) => {
        socket.close();
        if (error) reject(error);
        else resolve();
      });
    });

  const request = (pathname, method = 'GET') =>
    new Promise((resolve, reject) => {
      const req = http.request(
        { host: '127.0.0.1', port: Number(env.HEALTH_PORT), path: pathname, method },
        (res) => {
          let body = '';
          res.on('data', (chunk) => {
            body += chunk;
          });
          res.on('end', () => resolve({ status: res.statusCode, headers: res.headers, body }));
        },
      );
      req.on('error', reject);
      req.end();
    });

  const stop = async () => {
    if (child.exitCode === null) {
      child.kill('SIGTERM');
    }
    return exited;
  };

  return {
    child,
    workDir,
    env,
    exited,
    waitFor,
    sendSyslog,
    request,
    stop,
    getOutput: () => output,
    cleanup: async () => {
      await stop();
      fs.rmSync(workDir, { recursive: true, force: true });
    },
  };
};
