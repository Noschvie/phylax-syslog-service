// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import http from 'http';
import { CONTENT_TYPE as METRICS_CONTENT_TYPE } from './utils/metricsRegistry.js';
import { STATUS } from './health.js';
import { getLogger } from './utils/logger.js';

const logger = getLogger('HttpServer');

/**
 * HTTP server for monitoring:
 *   GET /health   JSON health report; 200 for ok/degraded, 503 for fail
 *   GET /metrics  Prometheus text format
 */
export function createHttpServer({ getHealth, renderMetrics }) {
  const server = http.createServer((req, res) => {
    const send = (statusCode, contentType, body) => {
      res.writeHead(statusCode, {
        'Content-Type': contentType,
        'Cache-Control': 'no-store',
      });
      res.end(req.method === 'HEAD' ? undefined : body);
    };

    if (req.method !== 'GET' && req.method !== 'HEAD') {
      res.writeHead(405, { Allow: 'GET, HEAD' });
      res.end();
      return;
    }

    const { pathname } = new URL(req.url, 'http://localhost');

    try {
      if (pathname === '/health') {
        const health = getHealth();
        const statusCode = health.status === STATUS.FAIL ? 503 : 200;
        send(statusCode, 'application/json; charset=utf-8', `${JSON.stringify(health, null, 2)}\n`);
      } else if (pathname === '/metrics') {
        send(200, METRICS_CONTENT_TYPE, renderMetrics());
      } else {
        send(404, 'text/plain; charset=utf-8', 'Not found\n');
      }
    } catch (error) {
      logger.error({ err: error, path: pathname }, 'Error handling HTTP request');
      send(500, 'text/plain; charset=utf-8', 'Internal error\n');
    }
  });

  // An error of the monitoring server (e.g. port in use) must not take down
  // the syslog receiver - Docker will report the container as unhealthy instead.
  server.on('error', (error) => {
    logger.error({ err: error }, 'HTTP server error');
  });

  return server;
}
