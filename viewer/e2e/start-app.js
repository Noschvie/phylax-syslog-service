// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Prepares the test database and starts the viewer with sign-in against the
// Keycloak test double. Never inherits real endpoint or OIDC settings.
const { execFileSync, spawn } = require('node:child_process');
const paths = require('./paths');

const go = (args) => execFileSync('go', args, { cwd: paths.viewer, stdio: 'inherit' });
// -buildvcs=false: in containers git refuses the mounted checkout
// ("dubious ownership"), and the test binaries need no VCS stamp.
go(['build', '-buildvcs=false', '-o', paths.seed, './e2e/seed']);
execFileSync(paths.seed, ['prepare', paths.fixture, paths.database], { stdio: 'inherit' });

const child = spawn('go', ['run', '-buildvcs=false', './cmd/phylax-syslog-viewer'], {
  cwd: paths.viewer,
  stdio: 'inherit',
  // Settings of the environment are overridden, so no real database or
  // Keycloak is used by accident.
  env: {
    ...process.env,
    HTTP_ADDR: '127.0.0.1:4173',
    DB_PATH: paths.database,
    LIVE_POLL_INTERVAL: '200ms',
    HOST_QUIET_AFTER: '24h',
    OIDC_ISSUER_URL: 'http://127.0.0.1:4174/realms/test',
    OIDC_CLIENT_ID: 'phylax-syslog-viewer',
    OIDC_CLIENT_SECRET: 'e2e-secret',
    OIDC_CALLBACK_URL: 'http://127.0.0.1:4173/auth/callback',
    OIDC_COOKIE_SECURE: 'false',
    TZ: 'UTC',
    NO_PROXY: '127.0.0.1,localhost',
    no_proxy: '127.0.0.1,localhost',
  },
});
child.on('error', (error) => {
  console.error(error);
  process.exitCode = 1;
});
child.on('exit', (code, signal) => {
  process.exitCode = code ?? (signal ? 1 : 0);
});
for (const signal of ['SIGINT', 'SIGTERM']) {
  process.on(signal, () => child.kill(signal));
}
