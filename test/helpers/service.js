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
// Supports both Node.js (src/index.js) and Go (service/phylax-syslog-service)
// Set PHYLAX_SERVICE_COMMAND environment variable to override the service command.

const projectRoot = path.join(path.dirname(fileURLToPath(import.meta.url)), '../..');
const nodeEntryPoint = path.join(projectRoot, 'src/index.js');
const goEntryPoint = path.join(projectRoot, 'service/phylax-syslog-service.exe');

const randomPort = () => String(20000 + Math.floor(Math.random() * 20000));

export const startService = ({ preload, env: extraEnv = {} } = {}) => {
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

  // Determine which service to run
  let command, args, execOptions;
  const serviceCmd = process.env.PHYLAX_SERVICE_COMMAND;

  if (serviceCmd) {
    // Use specified command
    command = serviceCmd;
    args = [];
    execOptions = { cwd: workDir, env };
  } else if (fs.existsSync(goEntryPoint)) {
    // Use Go service if available
    command = goEntryPoint;
    args = [];
    execOptions = { cwd: workDir, env };
  } else {
    // Fall back to Node.js
    command = process.execPath;
    args = preload
      ? ['--import', `data:text/javascript,${preload}`, nodeEntryPoint]
      : [nodeEntryPoint];
    execOptions = { cwd: workDir, env };
  }

  const child = spawn(command, args, execOptions);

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
          res.on('end', () => resolve(body)); // Return body string directly for JSON parsing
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
