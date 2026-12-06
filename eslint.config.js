// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import js from '@eslint/js';
import prettierConfig from 'eslint-config-prettier';
import globals from 'globals';

// ESLint checks code quality, Prettier owns the formatting (.prettierrc).
// eslint-config-prettier comes last and switches off every rule that would
// conflict with Prettier.
export default [
  {
    ignores: ['node_modules/', 'coverage/', 'dist/', 'logs/', 'volumes/', 'viewer/'],
  },
  js.configs.recommended,
  {
    files: ['**/*.js'],
    languageOptions: {
      ecmaVersion: 'latest',
      sourceType: 'module',
      globals: {
        ...globals.node,
      },
    },
    linterOptions: {
      reportUnusedDisableDirectives: 'error',
    },
    rules: {
      'no-console': 'off',
      'no-unused-vars': ['error', { varsIgnorePattern: '^_', argsIgnorePattern: '^_' }],
      'no-unused-private-class-members': 'error',
    },
  },
  {
    // Mockup tools: Node scripts whose page.evaluate callbacks run in the browser.
    files: ['docs/design/mockups/**/*.mjs'],
    languageOptions: {
      ecmaVersion: 'latest',
      sourceType: 'module',
      globals: {
        ...globals.node,
        ...globals.browser,
      },
    },
  },
  {
    files: ['test/**/*.js'],
    languageOptions: {
      globals: {
        ...globals.jest,
      },
    },
  },
  prettierConfig,
];
