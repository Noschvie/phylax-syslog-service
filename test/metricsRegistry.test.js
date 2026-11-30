// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import { MetricsRegistry } from '../src/utils/metricsRegistry.js';

describe('MetricsRegistry', () => {
  let registry;

  beforeEach(() => {
    registry = new MetricsRegistry();
  });

  test('renders counters with HELP, TYPE and labels', () => {
    const counter = registry.counter({
      name: 'test_messages_total',
      help: 'Messages',
      labelNames: ['format'],
    });
    counter.inc({ format: 'rfc5424' });
    counter.inc({ format: 'rfc5424' }, 2);
    counter.inc({ format: 'fallback' });

    expect(registry.render()).toBe(
      [
        '# HELP test_messages_total Messages',
        '# TYPE test_messages_total counter',
        'test_messages_total{format="rfc5424"} 3',
        'test_messages_total{format="fallback"} 1',
        '',
      ].join('\n'),
    );
    expect(counter.get({ format: 'rfc5424' })).toBe(3);
  });

  test('exports counters without labels and initial label sets as 0', () => {
    registry.counter({ name: 'test_errors_total', help: 'Errors' });
    registry.counter({
      name: 'test_runs_total',
      help: 'Runs',
      labelNames: ['result'],
      initialLabels: [{ result: 'success' }, { result: 'failure' }],
    });

    const output = registry.render();
    expect(output).toContain('\ntest_errors_total 0\n');
    expect(output).toContain('test_runs_total{result="success"} 0');
    expect(output).toContain('test_runs_total{result="failure"} 0');
  });

  test('rejects negative increments and unknown labels', () => {
    const counter = registry.counter({ name: 'test_total', help: 'x', labelNames: ['a'] });

    expect(() => counter.inc({}, -1)).toThrow(/cannot be decreased/);
    expect(() => counter.inc({ b: '1' })).toThrow(/Unknown label "b"/);
  });

  test('rejects duplicate metric names', () => {
    registry.counter({ name: 'test_total', help: 'x' });

    expect(() => registry.gauge({ name: 'test_total', help: 'y' })).toThrow(/already registered/);
  });

  test('escapes label values and help texts', () => {
    const counter = registry.counter({
      name: 'test_total',
      help: 'Line 1\nback\\slash',
      labelNames: ['host'],
    });
    counter.inc({ host: 'a"b\\c\nd' });

    const output = registry.render();
    expect(output).toContain('# HELP test_total Line 1\\nback\\\\slash');
    expect(output).toContain('test_total{host="a\\"b\\\\c\\nd"} 1');
  });

  test('gauges can be set directly or collected on every render', () => {
    const direct = registry.gauge({ name: 'test_direct', help: 'Direct' });
    direct.set(5);
    let current = 1;
    registry.gauge({ name: 'test_collected', help: 'Collected', collect: () => current });
    const labelled = registry.gauge({ name: 'test_labelled', help: 'L', labelNames: ['k'] });
    labelled.setCollector(() => [{ labels: { k: 'x' }, value: 7 }]);

    expect(registry.render()).toContain('test_collected 1');
    current = 2;
    const output = registry.render();
    expect(output).toContain('test_direct 5');
    expect(output).toContain('test_collected 2');
    expect(output).toContain('test_labelled{k="x"} 7');
  });

  test('a failing collector does not break the other metrics', () => {
    registry.gauge({
      name: 'test_broken',
      help: 'Broken',
      collect: () => {
        throw new Error('boom');
      },
    });
    registry.gauge({ name: 'test_fine', help: 'Fine', collect: () => 3 });

    const output = registry.render();
    expect(output).not.toContain('test_broken');
    expect(output).toContain('test_fine 3');
  });

  test('summaries export _sum and _count and time async functions', async () => {
    const summary = registry.summary({ name: 'test_duration_seconds', help: 'Duration' });
    summary.observe(0.5);
    const result = await summary.time(async () => {
      await new Promise((resolve) => setTimeout(resolve, 20));
      return 'done';
    });

    expect(result).toBe('done');
    expect(summary.count).toBe(2);
    expect(summary.sum).toBeGreaterThan(0.515);
    const output = registry.render();
    expect(output).toContain('# TYPE test_duration_seconds summary');
    expect(output).toMatch(/test_duration_seconds_sum 0\.5\d+/);
    expect(output).toContain('test_duration_seconds_count 2');
  });

  test('summary.time() also counts failing functions', async () => {
    const summary = registry.summary({ name: 'test_duration_seconds', help: 'Duration' });

    await expect(
      summary.time(async () => {
        throw new Error('fail');
      }),
    ).rejects.toThrow('fail');
    expect(summary.count).toBe(1);
  });

  test('counters can take their value from an external source', () => {
    let kernelValue = 5;
    registry.counter({ name: 'test_drops_total', help: 'Drops', collect: () => kernelValue });
    const missing = registry.counter({ name: 'test_missing_total', help: 'Missing' });
    missing.setCollector(() => null);

    expect(registry.render()).toContain('test_drops_total 5');
    kernelValue = 8;
    const output = registry.render();
    expect(output).toContain('test_drops_total 8');
    expect(output).not.toMatch(/^test_missing_total /m);
  });

  test('reset() keeps counters without labels and initial label sets at 0', () => {
    const counter = registry.counter({ name: 'test_total', help: 'x' });
    counter.inc({}, 5);
    registry.reset();

    expect(registry.render()).toContain('test_total 0');
  });
});
