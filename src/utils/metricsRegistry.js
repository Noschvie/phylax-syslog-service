// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Minimal metrics registry with Prometheus text exposition (format 0.0.4).
 * Supports counters, gauges (set directly or collected on scrape) and
 * summaries without quantiles (_sum and _count). No external dependency.
 */

const escapeLabelValue = (value) =>
  String(value).replace(/\\/g, '\\\\').replace(/\n/g, '\\n').replace(/"/g, '\\"');

const escapeHelp = (text) => text.replace(/\\/g, '\\\\').replace(/\n/g, '\\n');

const formatLabels = (labels) => {
  const entries = Object.entries(labels);
  if (entries.length === 0) return '';
  return `{${entries.map(([key, value]) => `${key}="${escapeLabelValue(value)}"`).join(',')}}`;
};

const formatValue = (value) => {
  if (Number.isNaN(value)) return 'NaN';
  if (value === Infinity) return '+Inf';
  if (value === -Infinity) return '-Inf';
  return String(value);
};

class Metric {
  constructor(type, { name, help, labelNames = [] }) {
    this.type = type;
    this.name = name;
    this.help = help;
    this.labelNames = labelNames;
    this.values = new Map(); // serialized labels -> { labels, value }
  }

  _key(labels) {
    for (const labelName of Object.keys(labels)) {
      if (!this.labelNames.includes(labelName)) {
        throw new Error(`Unknown label "${labelName}" for metric ${this.name}`);
      }
    }
    return this.labelNames.map((labelName) => labels[labelName] ?? '').join('\u0000');
  }

  _entry(labels) {
    const key = this._key(labels);
    if (!this.values.has(key)) {
      this.values.set(key, { labels: { ...labels }, value: 0 });
    }
    return this.values.get(key);
  }

  get(labels = {}) {
    return this.values.get(this._key(labels))?.value ?? 0;
  }

  reset() {
    this.values.clear();
  }

  _samples() {
    return Array.from(this.values.values()).map(({ labels, value }) => ({
      name: this.name,
      labels,
      value,
    }));
  }

  render() {
    const lines = [
      `# HELP ${this.name} ${escapeHelp(this.help)}`,
      `# TYPE ${this.name} ${this.type}`,
    ];
    for (const sample of this._samples()) {
      lines.push(`${sample.name}${formatLabels(sample.labels)} ${formatValue(sample.value)}`);
    }
    return lines.join('\n');
  }
}

class Counter extends Metric {
  /**
   * @param {object} options
   * @param {object[]} [options.initialLabels] - label sets exported as 0 from the start,
   *   so alerts and rate() work before the first increment
   */
  constructor(options) {
    super('counter', options);
    if (this.labelNames.length === 0) {
      this._entry({});
    }
    this.initialLabels = options.initialLabels || [];
    this.initialLabels.forEach((labels) => this._entry(labels));
    this.collector = options.collect || null;
  }

  /**
   * Take the value from an external source on every scrape (e.g. a kernel
   * counter) instead of inc(). The function returns a number or null (no sample).
   */
  setCollector(collect) {
    this.collector = collect;
  }

  _samples() {
    if (this.collector) {
      const value = this.collector();
      this.values.clear();
      if (typeof value === 'number') {
        this._entry({}).value = value;
      }
    }
    return super._samples();
  }

  reset() {
    super.reset();
    if (this.labelNames.length === 0) {
      this._entry({});
    }
    this.initialLabels.forEach((labels) => this._entry(labels));
  }

  inc(labels = {}, value = 1) {
    if (value < 0) {
      throw new Error(`Counter ${this.name} cannot be decreased`);
    }
    this._entry(labels).value += value;
  }
}

class Gauge extends Metric {
  constructor(options) {
    super('gauge', options);
    this.collector = options.collect || null;
  }

  set(labels, value) {
    if (typeof labels === 'number') {
      this._entry({}).value = labels;
      return;
    }
    this._entry(labels).value = value;
  }

  /**
   * Function called on every scrape. It returns a number (no labels) or an
   * array of { labels, value }. Replaces a previously set collector.
   */
  setCollector(collect) {
    this.collector = collect;
  }

  _samples() {
    if (this.collector) {
      const result = this.collector();
      this.values.clear();
      if (typeof result === 'number') {
        this.set(result);
      } else if (Array.isArray(result)) {
        result.forEach(({ labels, value }) => this.set(labels, value));
      }
    }
    return super._samples();
  }
}

class Summary extends Metric {
  constructor(options) {
    super('summary', options);
    this.sum = 0;
    this.count = 0;
  }

  observe(value) {
    this.sum += value;
    this.count += 1;
  }

  /**
   * Measure the duration of an async function in seconds
   */
  async time(fn) {
    const start = process.hrtime.bigint();
    try {
      return await fn();
    } finally {
      this.observe(Number(process.hrtime.bigint() - start) / 1e9);
    }
  }

  reset() {
    this.sum = 0;
    this.count = 0;
  }

  _samples() {
    return [
      { name: `${this.name}_sum`, labels: {}, value: this.sum },
      { name: `${this.name}_count`, labels: {}, value: this.count },
    ];
  }
}

export class MetricsRegistry {
  constructor() {
    this.metrics = new Map();
  }

  _register(metric) {
    if (this.metrics.has(metric.name)) {
      throw new Error(`Metric ${metric.name} is already registered`);
    }
    this.metrics.set(metric.name, metric);
    return metric;
  }

  counter(options) {
    return this._register(new Counter(options));
  }

  gauge(options) {
    return this._register(new Gauge(options));
  }

  summary(options) {
    return this._register(new Summary(options));
  }

  /**
   * Prometheus text exposition of all metrics
   */
  render() {
    const blocks = [];
    for (const metric of this.metrics.values()) {
      try {
        blocks.push(metric.render());
      } catch {
        // A failing collector must not break the whole scrape
      }
    }
    return `${blocks.join('\n')}\n`;
  }

  /**
   * Reset all values (tests)
   */
  reset() {
    this.metrics.forEach((metric) => metric.reset());
  }
}

export const CONTENT_TYPE = 'text/plain; version=0.0.4; charset=utf-8';
