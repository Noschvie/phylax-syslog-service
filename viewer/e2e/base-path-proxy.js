// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Minimal reverse proxy like a Nginx Proxy Manager custom location "/syslog/"
// without forward path: requests below /syslog/ go to the viewer on 4175 with
// the path unchanged, everything else is answered by the proxy itself (the
// "other application" on the same host). Responses are streamed, so the live
// view's server-sent events pass without buffering.
//
// The proxy sends misleading X-Forwarded-* headers: the viewer must build its
// URLs from BASE_PATH and OIDC_CALLBACK_URL only (requirement P-5).
const http = require('node:http');

const listen = { host: '127.0.0.1', port: 4176 };
const upstream = { host: '127.0.0.1', port: 4175 };
const prefix = '/syslog/';

const server = http.createServer((req, res) => {
  if (req.url === '/proxy/health') {
    res.writeHead(200, { 'content-type': 'text/plain' });
    return res.end('ok');
  }
  if (!req.url.startsWith(prefix)) {
    res.writeHead(404, { 'content-type': 'text/plain', 'x-served-by': 'base-path-proxy' });
    return res.end('Not the viewer: outside /syslog/');
  }
  const forwarded = http.request(
    {
      ...upstream,
      method: req.method,
      path: req.url,
      headers: {
        ...req.headers,
        'x-forwarded-host': 'wrong.example.org',
        'x-forwarded-proto': 'https',
        'x-forwarded-prefix': '/wrong',
        'x-forwarded-for': req.socket.remoteAddress,
      },
    },
    (upstreamRes) => {
      res.writeHead(upstreamRes.statusCode, upstreamRes.headers);
      upstreamRes.pipe(res);
    },
  );
  forwarded.on('error', (error) => {
    if (!res.headersSent) {
      res.writeHead(502, { 'content-type': 'text/plain' });
      res.end(`Bad gateway: ${error.message}`);
    } else {
      res.destroy(error);
    }
  });
  // The browser closed the page (e.g. the live stream): close upstream too.
  res.on('close', () => forwarded.destroy());
  req.pipe(forwarded);
});

server.listen(listen.port, listen.host, () =>
  console.log(`Base path proxy on ${listen.host}:${listen.port}${prefix} → ${upstream.port}`),
);
