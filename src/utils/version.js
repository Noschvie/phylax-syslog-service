// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

import './env.js';
import fs from 'fs';
import path from 'path';
import { fileURLToPath } from 'url';

/**
 * Version of the running service: APP_VERSION (set in the Docker image from
 * the image tag, e.g. 2026.12.01.1 or development), otherwise "dev".
 */
const readPackageVersion = () => {
  try {
    const packagePath = path.join(
      path.dirname(fileURLToPath(import.meta.url)),
      '../../package.json',
    );
    return JSON.parse(fs.readFileSync(packagePath, 'utf-8')).version;
  } catch {
    return 'unknown';
  }
};

export const appVersion = process.env.APP_VERSION || `dev (package ${readPackageVersion()})`;
