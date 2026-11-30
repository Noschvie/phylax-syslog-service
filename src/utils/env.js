// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Loads `.env` from the current working directory into process.env.
 *
 * Every module that reads process.env at import time (logger.js, config.js)
 * imports this module first. ES modules are evaluated in import order, so the
 * variables from `.env` are available before the first read. Variables that are
 * already set in the environment take precedence over `.env`.
 */
import dotenv from 'dotenv';

dotenv.config({ quiet: true });
