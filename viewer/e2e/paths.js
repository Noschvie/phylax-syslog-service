// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Shared paths of start-app.js and mock-oidc.js.
const os = require('node:os');
const path = require('node:path');

const work = path.join(os.tmpdir(), 'phylax-syslog-viewer-e2e');
module.exports = {
  work,
  database: path.join(work, 'syslog.db'),
  seed: path.join(work, process.platform === 'win32' ? 'seed.exe' : 'seed'),
  viewerBinary: path.join(work, process.platform === 'win32' ? 'viewer.exe' : 'viewer'),
  broker: path.join(work, process.platform === 'win32' ? 'broker.exe' : 'broker'),
  viewer: path.resolve(__dirname, '..'),
  fixture: path.resolve(__dirname, '..', '..', 'build', 'fixture', 'syslog.db'),
};
