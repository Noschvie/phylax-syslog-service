// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Local test double only: it is not a Keycloak implementation. It signs ID
// and access tokens (RS256) with Keycloak's claims, shows a minimal login
// form and records logouts. /test/messages adds a message to the viewer's
// test database (live view), /test/burst many over some seconds. /test/service/health stands in for the health
// report of the syslog service (SYSLOG_SERVICE_URL, service page and status
// bar), with fixed values for the screenshots. /test/service/api/hosts/…
// stands in for the service's delete routes (SERVICE_API_TOKEN e2e-service-token):
// it records the deletions (/test/deletions) and deletes nothing.
const http = require('node:http');
const crypto = require('node:crypto');
const { execFile } = require('node:child_process');
const nodeUrl = require('node:url');
const paths = require('./paths');

const origin = 'http://127.0.0.1:4174';
const issuer = `${origin}/realms/test`;
const clientId = 'phylax-syslog-viewer';
// Registered redirect URIs and the matching post-logout URIs: the viewer at
// the root and the one below /syslog behind base-path-proxy.js.
const clients = {
  'http://127.0.0.1:4173/auth/callback': 'http://127.0.0.1:4173/',
  'http://127.0.0.1:4176/syslog/auth/callback': 'http://127.0.0.1:4176/syslog/',
};
const postLogoutURIs = Object.values(clients);
// alice has the client role, bob is a valid user without it.
const users = { alice: ['syslog-viewer'], bob: ['other-role'] };
const { privateKey, publicKey } = crypto.generateKeyPairSync('rsa', { modulusLength: 2048 });
const jwk = { ...publicKey.export({ format: 'jwk' }), kid: 'e2e-key', use: 'sig', alg: 'RS256' };
const codes = new Map();
let logouts = [];
let deletions = [];
const deletionJobs = new Map();
let deletionDurationMs = 50;
let deletionFailure = '';
let deletionKeepsHost = false;
const serviceToken = 'e2e-service-token';
const deletePrefix = '/test/service/api/hosts/';

function json(res, status, value) {
  res.writeHead(status, { 'content-type': 'application/json' });
  res.end(JSON.stringify(value));
}

function deletionStatus(job) {
  const elapsed = Date.now() - job.started;
  const finished = elapsed >= job.duration;
  return {
    state: finished ? (job.error ? 'failed' : 'done') : 'running',
    variant: job.removeHost ? 'removeHost' : 'deleteMessages',
    startedAt: new Date(job.started).toISOString(),
    deletedMessages: finished ? 4 : Math.min(3, Math.floor((elapsed / job.duration) * 4)),
    deletedFiles: finished ? 2 : 0,
    deletedHistoryRows: finished && job.removeHost ? 3 : 0,
    durationMs: elapsed,
    error: finished ? job.error : '',
    hostEntryKept: finished && job.removeHost && !job.error && job.keepsHost,
  };
}

function redirect(res, location) {
  res.writeHead(303, { location });
  res.end();
}

function sign(claims) {
  const encode = (value) => Buffer.from(JSON.stringify(value)).toString('base64url');
  const content = `${encode({ alg: 'RS256', kid: 'e2e-key', typ: 'JWT' })}.${encode(claims)}`;
  return `${content}.${crypto.sign('RSA-SHA256', Buffer.from(content), privateKey).toString('base64url')}`;
}

async function form(req) {
  const chunks = [];
  for await (const chunk of req) chunks.push(chunk);
  return new URLSearchParams(Buffer.concat(chunks).toString());
}

function authorizedClient(req, params) {
  const basic = 'Basic ' + Buffer.from(`${clientId}:e2e-secret`).toString('base64');
  return (
    req.headers.authorization === basic ||
    (params.get('client_id') === clientId && params.get('client_secret') === 'e2e-secret')
  );
}

function validAuthRequest(q) {
  return (
    q.get('client_id') === clientId &&
    Object.hasOwn(clients, q.get('redirect_uri')) &&
    q.get('response_type') === 'code' &&
    q.get('code_challenge_method') === 'S256' &&
    q.get('state') &&
    q.get('nonce') &&
    q.get('code_challenge')
  );
}

const server = http.createServer(async (req, res) => {
  try {
    const url = new nodeUrl.URL(req.url, origin);
    const p = url.pathname;
    if (p === '/test/health') return json(res, 200, { ok: true });
    if (p === '/test/service/health') {
      return json(res, 200, {
        status: 'degraded',
        version: 'e2e',
        checks: {
          udp: { status: 'ok', message: 'listening on 0.0.0.0:514' },
          storage: { status: 'ok', message: 'writable' },
          database: { status: 'ok', message: 'open' },
          retention: { status: 'degraded', message: 'last run failed' },
        },
      });
    }
    if (p === '/test/service/api/deletions' && req.method === 'GET') {
      if (req.headers.authorization !== 'Bearer ' + serviceToken) {
        return json(res, 401, { error: 'unauthorized' });
      }
      const state = url.searchParams.get('state');
      const jobs = Object.fromEntries(
        [...deletionJobs]
          .map(([host, job]) => [host, deletionStatus(job)])
          .filter(([, job]) => !state || job.state === state),
      );
      return json(res, 200, jobs);
    }
    if (p.startsWith(deletePrefix) && req.method === 'GET' && p.endsWith('/deletion')) {
      if (req.headers.authorization !== 'Bearer ' + serviceToken) {
        return json(res, 401, { error: 'unauthorized' });
      }
      const host = decodeURIComponent(p.slice(deletePrefix.length, -'/deletion'.length));
      const job = deletionJobs.get(host);
      return json(res, 200, job ? deletionStatus(job) : { state: 'none' });
    }
    if (p.startsWith(deletePrefix) && req.method === 'DELETE') {
      if (req.headers.authorization !== `Bearer ${serviceToken}`) {
        return json(res, 401, { error: 'unauthorized' });
      }
      const rest = url.pathname.slice(deletePrefix.length);
      const removeHost = !rest.endsWith('/messages');
      const host = decodeURIComponent(removeHost ? rest : rest.slice(0, -'/messages'.length));
      const previous = deletionJobs.get(host);
      if (previous && deletionStatus(previous).state === 'running') {
        return json(res, 409, { error: 'already running' });
      }
      deletions.push({ host, removeHost });
      const job = {
        removeHost,
        started: Date.now(),
        duration: deletionDurationMs,
        error: deletionFailure,
        keepsHost: deletionKeepsHost,
      };
      deletionJobs.set(host, job);
      return json(res, 202, deletionStatus(job));
    }
    if (p === '/test/deletions' && req.method === 'GET') return json(res, 200, deletions);
    if (p === '/test/deletions' && req.method === 'POST') {
      const params = await form(req);
      deletionDurationMs = Number(params.get('durationMs')) || 50;
      deletionFailure = params.get('error') || '';
      deletionKeepsHost = params.get('keepsHost') === 'true';
      return json(res, 200, {});
    }
    if (p === '/test/deletions' && req.method === 'DELETE') {
      deletions = [];
      deletionJobs.clear();
      deletionDurationMs = 50;
      deletionFailure = '';
      deletionKeepsHost = false;
      return json(res, 200, {});
    }
    if (p === '/test/logouts' && req.method === 'GET') return json(res, 200, logouts);
    if (p === '/test/logouts' && req.method === 'DELETE') {
      logouts = [];
      return json(res, 200, {});
    }
    if (p === '/test/messages' && req.method === 'POST') {
      const params = await form(req);
      return execFile(
        paths.seed,
        [
          'insert',
          paths.database,
          params.get('host'),
          params.get('severity'),
          params.get('text'),
          ...(params.get('tag') ? [params.get('tag')] : []),
        ],
        (error) =>
          error ? json(res, 500, { error: String(error) }) : json(res, 200, { ok: true }),
      );
    }
    // Starts a burst of messages and answers at once (F-2 load test).
    if (p === '/test/burst' && req.method === 'POST') {
      const params = await form(req);
      execFile(paths.seed, [
        'burst',
        paths.database,
        params.get('host'),
        params.get('count'),
        params.get('seconds'),
      ]);
      return json(res, 202, { started: true });
    }
    if (p === '/realms/test/.well-known/openid-configuration') {
      return json(res, 200, {
        issuer,
        authorization_endpoint: `${issuer}/protocol/openid-connect/auth`,
        token_endpoint: `${issuer}/protocol/openid-connect/token`,
        jwks_uri: `${issuer}/protocol/openid-connect/certs`,
        end_session_endpoint: `${issuer}/protocol/openid-connect/logout`,
        response_types_supported: ['code'],
        subject_types_supported: ['public'],
        id_token_signing_alg_values_supported: ['RS256'],
      });
    }
    if (p === '/realms/test/protocol/openid-connect/certs') return json(res, 200, { keys: [jwk] });
    if (p === '/realms/test/protocol/openid-connect/auth' && req.method === 'GET') {
      if (!validAuthRequest(url.searchParams))
        return json(res, 400, { error: 'invalid_authorization_request' });
      res.writeHead(200, { 'content-type': 'text/html; charset=utf-8' });
      return res.end(`<!doctype html><title>Test Keycloak</title><h1>Test Keycloak</h1>
        <form method="post"><label>Username <input name="username" required></label>
        <label>Password <input name="password" type="password" required></label>
        <button type="submit">Sign in</button></form>`);
    }
    if (p === '/realms/test/protocol/openid-connect/auth' && req.method === 'POST') {
      const q = url.searchParams;
      const params = await form(req);
      const username = params.get('username');
      if (!users[username] || params.get('password') !== 'test-password' || !validAuthRequest(q)) {
        return json(res, 400, { error: 'invalid_login' });
      }
      const code = crypto.randomBytes(24).toString('base64url');
      codes.set(code, {
        username,
        nonce: q.get('nonce'),
        challenge: q.get('code_challenge'),
        redirectUri: q.get('redirect_uri'),
      });
      const dest = new nodeUrl.URL(q.get('redirect_uri'));
      dest.searchParams.set('state', q.get('state'));
      dest.searchParams.set('code', code);
      return redirect(res, dest.toString());
    }
    if (p === '/realms/test/protocol/openid-connect/token' && req.method === 'POST') {
      const params = await form(req);
      if (!authorizedClient(req, params)) return json(res, 401, { error: 'invalid_client' });
      const code = codes.get(params.get('code'));
      codes.delete(params.get('code'));
      const challenge = crypto
        .createHash('sha256')
        .update(params.get('code_verifier') || '')
        .digest('base64url');
      if (
        params.get('grant_type') !== 'authorization_code' ||
        !code ||
        code.challenge !== challenge ||
        params.get('redirect_uri') !== code.redirectUri
      ) {
        return json(res, 400, { error: 'invalid_grant' });
      }
      const now = Math.floor(Date.now() / 1000);
      const base = {
        iss: issuer,
        sub: `${code.username}-id`,
        iat: now,
        exp: now + 300,
        preferred_username: code.username,
      };
      return json(res, 200, {
        token_type: 'Bearer',
        expires_in: 300,
        id_token: sign({ ...base, aud: clientId, azp: clientId, nonce: code.nonce }),
        access_token: sign({
          ...base,
          aud: 'account',
          azp: clientId,
          typ: 'Bearer',
          resource_access: {
            [clientId]: { roles: users[code.username] },
            account: { roles: ['view-profile'] },
          },
        }),
      });
    }
    if (p === '/realms/test/protocol/openid-connect/logout') {
      // Like Keycloak: post_logout_redirect_uri needs id_token_hint or client_id.
      const postLogout = url.searchParams.get('post_logout_redirect_uri');
      if (!postLogoutURIs.includes(postLogout) || url.searchParams.get('client_id') !== clientId)
        return json(res, 400, { error: 'invalid_logout' });
      logouts.push({ idTokenHint: Boolean(url.searchParams.get('id_token_hint')) });
      return redirect(res, postLogout);
    }
    json(res, 404, { error: 'not_found' });
  } catch (error) {
    console.error(error);
    if (!res.headersSent) json(res, 500, { error: 'mock_failure' });
    else res.destroy(error);
  }
});

server.listen(4174, '127.0.0.1', () => console.log('Keycloak test double on 127.0.0.1:4174'));
