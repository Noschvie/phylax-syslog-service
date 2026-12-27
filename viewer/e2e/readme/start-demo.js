// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Starts the viewer with invented data for the README screenshots: demo
// database (seed demo), MQTT broker with discovery.json, health report of a
// healthy service. Sign-in uses the Keycloak test double (../mock-oidc.js).
const { execFileSync, spawn } = require('node:child_process');
const http = require('node:http');
const path = require('node:path');
const paths = require('../paths');

const database = path.join(paths.work, 'demo.db');
const version = '2026.12.27';
const go = (output, source) =>
  execFileSync(
    'go',
    ['build', '-buildvcs=false', `-ldflags=-X main.version=${version}`, '-o', output, source],
    {
      cwd: paths.viewer,
      stdio: 'inherit',
    },
  );
go(paths.seed, './e2e/seed');
go(paths.broker, './e2e/broker');
go(paths.viewerBinary, './cmd/phylax-syslog-viewer');
execFileSync(paths.seed, ['demo', paths.fixture, database], { stdio: 'inherit' });

const report = {
  '/health': {
    status: 'ok',
    version,
    checks: {
      database: { status: 'ok', message: '12.4 MB, 0 messages pending' },
      storage: { status: 'ok', message: 'Log directory /var/log/syslog is writable' },
      udp: { status: 'ok', message: 'Listening on UDP port 514' },
    },
  },
  '/api/settings': { dbRetentionDays: 14, statsRetentionDays: 400 },
};
http
  .createServer((req, res) => {
    res.writeHead(report[req.url] ? 200 : 404, { 'content-type': 'application/json' });
    res.end(JSON.stringify(report[req.url] ?? {}));
  })
  .listen(4178, '127.0.0.1');

const children = [];
const start = (command, args, options) => {
  const child = spawn(command, args, options);
  children.push(child);
  child.on('exit', (code) => process.exit(code ?? 1));
  return child;
};
const broker = start(paths.broker, ['127.0.0.1:4177', path.join(__dirname, 'discovery.json')], {
  stdio: ['ignore', 'pipe', 'inherit'],
});
broker.stdout.once('data', () =>
  start(paths.viewerBinary, [], {
    stdio: 'inherit',
    env: {
      ...process.env,
      HTTP_ADDR: '127.0.0.1:4173',
      DB_PATH: database,
      OIDC_ISSUER_URL: 'http://127.0.0.1:4174/realms/test',
      OIDC_CLIENT_ID: 'phylax-syslog-viewer',
      OIDC_CLIENT_SECRET: 'e2e-secret',
      OIDC_CALLBACK_URL: 'http://127.0.0.1:4173/auth/callback',
      OIDC_COOKIE_SECURE: 'false',
      SYSLOG_SERVICE_URL: 'http://127.0.0.1:4178',
      SERVICE_API_TOKEN: '',
      MQTT_BROKER: 'mqtt://127.0.0.1:4177',
      MQTT_USERNAME: '',
      MQTT_PASSWORD: '',
      MQTT_CLIENT_ID: '',
      BASE_PATH: '',
      TZ: 'UTC',
    },
  }),
);

for (const signal of ['SIGINT', 'SIGTERM', 'exit']) {
  process.on(signal, () => {
    children.forEach((child) => child.kill());
    if (signal !== 'exit') process.exit(0);
  });
}
