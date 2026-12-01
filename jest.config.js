// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Contract tests of the service binary (test/contract), see docs/development.md
export default {
  testEnvironment: 'node',
  transform: {},
  testMatch: ['**/test/contract/**/*.test.js'],
  testTimeout: 30000,
  forceExit: true,
  detectOpenHandles: true,
};
