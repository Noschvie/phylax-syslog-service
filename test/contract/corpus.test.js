// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Golden corpus: structure of the recorded reference results.
 *
 * Every file in corpus/ records how the Node.js implementation parsed and
 * formatted a datagram (test/contract/corpus.generator.js). The Go service
 * is checked against them in service/internal/message/corpus_test.go; this
 * test only makes sure no file is incomplete.
 */

import fs from 'fs';
import path from 'path';
import { fileURLToPath } from 'url';

const CORPUS_DIR = path.join(path.dirname(fileURLToPath(import.meta.url)), 'corpus');
const corpusFiles = fs.readdirSync(CORPUS_DIR).filter((f) => f.endsWith('.json'));

describe('Golden corpus', () => {
  test('is not empty', () => {
    expect(corpusFiles.length).toBeGreaterThan(40);
  });

  test.each(corpusFiles)('%s is complete', (filename) => {
    const corpus = JSON.parse(fs.readFileSync(path.join(CORPUS_DIR, filename), 'utf-8'));

    expect(corpus.name).toBe(filename.replace(/\.json$/, ''));
    expect(typeof corpus.timeZone).toBe('string');
    expect(corpus.datagram.hex).toMatch(/^([0-9a-f]{2})*$/);
    expect(Number.isNaN(Date.parse(corpus.receptionTime))).toBe(false);
    expect(typeof corpus.outputs.standard).toBe('string');
    expect(typeof corpus.outputs.extended).toBe('string');
    expect(['rfc5424', 'rfc3164', 'phylax', 'fallback']).toContain(corpus.parsed.format);
    for (const field of ['hostname', 'facilityName', 'levelName', 'message', 'timestamp']) {
      expect(typeof corpus.parsed[field]).toBe('string');
    }
    for (const field of ['priority', 'facility', 'level']) {
      expect(typeof corpus.parsed[field]).toBe('number');
    }
    expect(typeof corpus.parsed.parseError).toBe('boolean');
  });
});
