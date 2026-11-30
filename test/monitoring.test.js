// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import fs from 'fs';
import { startService } from './helpers/service.js';

// GET /health and GET /metrics of the running service

const metricValue = (metricsText, sample) => {
  const line = metricsText.split('\n').find((l) => l.startsWith(`${sample} `));
  return line === undefined ? undefined : Number(line.split(' ').pop());
};

describe('Monitoring endpoints', () => {
  let service;

  beforeEach(async () => {
    service = startService({ env: { SYSLOG_FLUSH_INTERVAL: '200', APP_VERSION: 'test-1.2.3' } });
    await service.waitFor('Health and metrics on');
  });

  afterEach(async () => {
    await service.cleanup();
  });

  test('GET /health reports ok with all checks', async () => {
    const response = await service.request('/health');

    expect(response.status).toBe(200);
    expect(response.headers['content-type']).toMatch(/^application\/json/);
    const health = JSON.parse(response.body);
    expect(health.status).toBe('ok');
    expect(health.version).toBe('test-1.2.3');
    expect(Object.keys(health.checks).sort()).toEqual(
      ['compression', 'database', 'flush', 'loggers', 'retention', 'storage', 'udp'].sort(),
    );
  });

  test('GET /health answers 503 when the log directory disappears', async () => {
    fs.rmSync(service.workDir, { recursive: true, force: true });

    const response = await service.request('/health');

    expect(response.status).toBe(503);
    const health = JSON.parse(response.body);
    expect(health.status).toBe('fail');
    expect(health.checks.storage.status).toBe('fail');
  });

  test('GET /metrics counts received and written messages', async () => {
    await service.sendSyslog('<14>Nov 30 21:00:00 host1 app: one');
    await service.sendSyslog('<134>1 2026-11-30T20:00:00Z host2 app - - - two');
    await service.sendSyslog('not a syslog message');
    await service.waitFor('Created logger for: 127.0.0.1');
    // wait for a flush
    await new Promise((resolve) => setTimeout(resolve, 600));

    const response = await service.request('/metrics');

    expect(response.status).toBe(200);
    expect(response.headers['content-type']).toBe('text/plain; version=0.0.4; charset=utf-8');
    const metrics = response.body;
    expect(metricValue(metrics, 'phylax_syslog_messages_received_total{format="rfc3164"}')).toBe(1);
    expect(metricValue(metrics, 'phylax_syslog_messages_received_total{format="rfc5424"}')).toBe(1);
    expect(metricValue(metrics, 'phylax_syslog_messages_received_total{format="fallback"}')).toBe(
      1,
    );
    expect(metricValue(metrics, 'phylax_syslog_messages_received_total{format="phylax"}')).toBe(0);
    expect(metricValue(metrics, 'phylax_syslog_lines_written_total')).toBe(3);
    expect(metricValue(metrics, 'phylax_syslog_write_errors_total')).toBe(0);
    expect(metricValue(metrics, 'phylax_syslog_loggers_active')).toBe(3);
    expect(metricValue(metrics, 'phylax_syslog_buffered_lines')).toBe(0);
    expect(metricValue(metrics, 'phylax_syslog_last_flush_timestamp_seconds')).toBeGreaterThan(0);
    expect(metrics).toContain('phylax_syslog_build_info{version="test-1.2.3"');
    expect(metrics).toContain('# TYPE phylax_syslog_write_duration_seconds summary');
    expect(metricValue(metrics, 'process_resident_memory_bytes')).toBeGreaterThan(0);
    expect(metricValue(metrics, 'phylax_syslog_udp_receive_buffer_bytes')).toBeGreaterThan(0);
    if (process.platform === 'linux') {
      expect(metricValue(metrics, 'phylax_syslog_udp_receive_drops_total')).toBe(0);
    }
  });

  test('HEAD works, unknown paths answer 404 and other methods 405', async () => {
    const head = await service.request('/health', 'HEAD');
    expect(head.status).toBe(200);
    expect(head.body).toBe('');

    expect((await service.request('/unknown')).status).toBe(404);
    expect((await service.request('/health', 'POST')).status).toBe(405);
  });

  test('listens on 127.0.0.1 by default', async () => {
    expect(service.getOutput()).toContain(
      `Health and metrics on http://127.0.0.1:${service.env.HEALTH_PORT}`,
    );
  });
});
