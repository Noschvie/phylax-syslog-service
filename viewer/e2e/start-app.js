// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Prepares the test database and starts the viewer twice with sign-in against
// the Keycloak test double: at the root and below /syslog. Never inherits real
// endpoint or OIDC settings.
const { execFileSync, spawn } = require('node:child_process');
const path = require('node:path');
const paths = require('./paths');

const go = (args) => execFileSync('go', args, { cwd: paths.viewer, stdio: 'inherit' });
// -buildvcs=false: in containers git refuses the mounted checkout
// ("dubious ownership"), and the test binaries need no VCS stamp.
go(['build', '-buildvcs=false', '-o', paths.seed, './e2e/seed']);
execFileSync(paths.seed, ['prepare', paths.fixture, paths.database], { stdio: 'inherit' });

// One build for both instances.
go(['build', '-buildvcs=false', '-o', paths.viewerBinary, './cmd/phylax-syslog-viewer']);

// MQTT broker with the Tasmota discovery messages of two fixture hosts (M-7).
go(['build', '-buildvcs=false', '-o', paths.broker, './e2e/broker']);
const brokerAddress = '127.0.0.1:4177';

// Settings of the environment are overridden, so no real database or
// Keycloak is used by accident.
const common = {
  ...process.env,
  DB_PATH: paths.database,
  LIVE_POLL_INTERVAL: '200ms',
  HOST_QUIET_AFTER: '24h',
  OIDC_ISSUER_URL: 'http://127.0.0.1:4174/realms/test',
  OIDC_CLIENT_ID: 'phylax-syslog-viewer',
  OIDC_CLIENT_SECRET: 'e2e-secret',
  OIDC_COOKIE_SECURE: 'false',
  // health report of the Keycloak test double (mock-oidc.js)
  SYSLOG_SERVICE_URL: 'http://127.0.0.1:4174/test/service',
  // delete routes of the test double (mock-oidc.js): enables deleting hosts
  SERVICE_API_TOKEN: 'e2e-service-token',
  // device names (e2e/broker with discovery.json)
  MQTT_BROKER: `mqtt://${brokerAddress}`,
  MQTT_USERNAME: '',
  MQTT_PASSWORD: '',
  MQTT_CLIENT_ID: '',
  BASE_PATH: '',
  TZ: 'UTC',
  NO_PROXY: '127.0.0.1,localhost',
  no_proxy: '127.0.0.1,localhost',
};

// The viewer at the root (flows.spec.js, visual.spec.js) and a second one
// below /syslog, reached through base-path-proxy.js on 4176 (base-path.spec.js).
const instances = [
  { HTTP_ADDR: '127.0.0.1:4173', OIDC_CALLBACK_URL: 'http://127.0.0.1:4173/auth/callback' },
  {
    HTTP_ADDR: '127.0.0.1:4175',
    BASE_PATH: '/syslog',
    OIDC_CALLBACK_URL: 'http://127.0.0.1:4176/syslog/auth/callback',
  },
];

const children = [];

// One process gone: stop the others, so Playwright notices.
function start(command, args, options) {
  const child = spawn(command, args, options);
  children.push(child);
  child.on('error', (error) => {
    console.error(error);
    process.exitCode = 1;
  });
  child.on('exit', (code, signal) => {
    if (code || signal) process.exitCode = code ?? 1;
    for (const other of children) if (other !== child && other.exitCode === null) other.kill();
  });
  return child;
}

// The viewers start once the broker listens ("ready").
const broker = start(paths.broker, [brokerAddress, path.join(__dirname, 'discovery.json')], {
  stdio: ['ignore', 'pipe', 'inherit'],
});
broker.stdout.once('data', () => {
  for (const env of instances) {
    start(paths.viewerBinary, [], { stdio: 'inherit', env: { ...common, ...env } });
  }
});

for (const signal of ['SIGINT', 'SIGTERM']) {
  process.on(signal, () => children.forEach((child) => child.kill(signal)));
}
