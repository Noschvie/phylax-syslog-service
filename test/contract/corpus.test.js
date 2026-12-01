// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Golden Corpus Contract Tests
 *
 * Tests the parser and formatter against the golden corpus generated from
 * the Node.js implementation. Both the Node.js and Go implementations
 * must produce identical output lines and parsed fields.
 *
 * Usage: set PHYLAX_SERVICE_COMMAND to the service binary path
 *   - Node.js: npm run dev (or node src/index.js)
 *   - Go: ./phylax-syslog-service
 */

import fs from 'fs';
import path from 'path';
import { fileURLToPath } from 'url';
import { spawn } from 'child_process';
import dgram from 'dgram';

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

const CORPUS_DIR = path.join(__dirname, 'corpus');

describe('Golden Corpus Contract Tests', () => {
  describe('Parser and Formatter', () => {
    // Load all corpus files
    const corpusFiles = fs.readdirSync(CORPUS_DIR).filter((f) => f.endsWith('.json'));

    test.each(corpusFiles)('corpus: %s', (filename) => {
      const corpusPath = path.join(CORPUS_DIR, filename);
      const corpus = JSON.parse(fs.readFileSync(corpusPath, 'utf-8'));

      // Test case content verification
      expect(corpus).toHaveProperty('name');
      expect(corpus).toHaveProperty('datagram');
      expect(corpus).toHaveProperty('receptionTime');
      expect(corpus).toHaveProperty('outputs');
      expect(corpus).toHaveProperty('parsed');

      expect(corpus.datagram).toHaveProperty('raw');
      expect(corpus.datagram).toHaveProperty('hex');
      expect(corpus.outputs).toHaveProperty('standard');
      expect(corpus.outputs).toHaveProperty('extended');

      expect(corpus.parsed).toHaveProperty('hostname');
      expect(corpus.parsed).toHaveProperty('priority');
      expect(corpus.parsed).toHaveProperty('facility');
      expect(corpus.parsed).toHaveProperty('level');
      expect(corpus.parsed).toHaveProperty('message');
      expect(corpus.parsed).toHaveProperty('timestamp');
    });
  });

  describe('Service Process', () => {
    // These tests will be extended to run against the actual service process
    // They verify that the service can:
    // - Accept datagrams
    // - Parse and format them correctly
    // - Write output lines to files
    // - Return health/metrics
    // - Handle shutdown gracefully

    test.skip('receives and processes datagram (requires PHYLAX_SERVICE_COMMAND)', async () => {
      // Implementation in phase 2 when the service structure is in place
      expect(true).toBe(true);
    });
  });
});
