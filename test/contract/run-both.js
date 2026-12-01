#!/usr/bin/env node
// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Contract Test Runner - runs tests against both implementations
 *
 * This script runs the contract tests (corpus and process) against:
 * 1. Node.js implementation (npm run dev)
 * 2. Go implementation (./service/phylax-syslog-service)
 *
 * Usage: node test/contract/run-both.js
 * Or set PHYLAX_SERVICE_COMMAND to test only one implementation
 */

import { spawn } from 'child_process';
import path from 'path';
import { fileURLToPath } from 'url';
import fs from 'fs';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const projectRoot = path.join(__dirname, '../..');
// Built with: cd service && go build ./cmd/phylax-syslog-service
const goBinary = path.join(
  projectRoot,
  process.platform === 'win32'
    ? 'service/phylax-syslog-service.exe'
    : 'service/phylax-syslog-service',
);

const implementations = [
  {
    name: 'Node.js',
    command: 'npm',
    args: ['run', 'dev'],
    cwd: projectRoot,
    timeout: 30000,
  },
  {
    name: 'Go',
    command: goBinary,
    args: [],
    cwd: projectRoot,
    timeout: 30000,
    // Check if binary exists first
    check: () => {
      return fs.existsSync(goBinary);
    },
  },
];

async function runTests(impl) {
  console.log(`\n${'='.repeat(60)}`);
  console.log(`Testing ${impl.name} Implementation`);
  console.log(`${'='.repeat(60)}\n`);

  // Set environment variable for service command
  process.env.PHYLAX_SERVICE_COMMAND = impl.command;

  // Run Jest tests with specific test suites
  return new Promise((resolve) => {
    const args = [
      'test',
      '--',
      'test/contract/corpus.test.js',
      'test/contract/process.test.js',
      '--detectOpenHandles',
      '--forceExit',
    ];

    const child = spawn('npm', args, {
      cwd: projectRoot,
      stdio: 'inherit',
      timeout: impl.timeout,
    });

    child.on('close', (code) => {
      console.log(`\n${impl.name} tests completed with exit code ${code}\n`);
      resolve(code === 0);
    });

    child.on('error', (err) => {
      console.error(`Failed to run ${impl.name} tests:`, err);
      resolve(false);
    });
  });
}

async function main() {
  const results = {};

  // If PHYLAX_SERVICE_COMMAND is set, only test that one
  if (process.env.PHYLAX_SERVICE_COMMAND) {
    console.log(`Testing specific implementation: ${process.env.PHYLAX_SERVICE_COMMAND}`);
    const success = await runTests({
      command: process.env.PHYLAX_SERVICE_COMMAND,
      args: [],
    });
    process.exit(success ? 0 : 1);
  }

  // Run tests for all available implementations
  for (const impl of implementations) {
    if (impl.check && !impl.check()) {
      console.log(`\n⚠️  Skipping ${impl.name}: binary not found at ${impl.command}\n`);
      continue;
    }

    const success = await runTests(impl);
    results[impl.name] = success;
  }

  // Print summary
  console.log(`\n${'='.repeat(60)}`);
  console.log('Test Summary');
  console.log(`${'='.repeat(60)}\n`);

  let allPassed = true;
  for (const [name, passed] of Object.entries(results)) {
    const status = passed ? '✅ PASS' : '❌ FAIL';
    console.log(`${status} - ${name}`);
    if (!passed) {
      allPassed = false;
    }
  }

  console.log();
  process.exit(allPassed ? 0 : 1);
}

main().catch((err) => {
  console.error('Fatal error:', err);
  process.exit(1);
});
