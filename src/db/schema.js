// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * Database schema of the message store.
 *
 * The service owns the schema: it creates and migrates the database on start.
 * The Phylax Syslog Viewer only reads it and checks the version first.
 * Reference documentation: docs/database.md (keep both in sync).
 *
 * Identification:
 *   PRAGMA application_id = APPLICATION_ID  (marks the file as a Phylax message store)
 *   PRAGMA user_version   = SCHEMA_VERSION  (number of applied migrations)
 */

// "PHLX" as a 32-bit integer
export const APPLICATION_ID = 0x50484c58;

/**
 * Migrations in order. Migration n (1-based) brings the schema from version
 * n-1 to n. Never change a released migration; add a new one instead.
 */
export const MIGRATIONS = [
  // 1: messages, full-text index, hosts
  `
  CREATE TABLE messages (
    id              INTEGER PRIMARY KEY,
    received_at     INTEGER NOT NULL,  -- reception time, Unix ms UTC
    timestamp       INTEGER NOT NULL,  -- message time (parsed or reception), Unix ms UTC
    sender          TEXT,              -- sender IP address
    hostname        TEXT    NOT NULL,
    facility        INTEGER,           -- 0..23
    severity        INTEGER,           -- 0 (emergency) .. 7 (debug)
    tag             TEXT,
    message         TEXT    NOT NULL,
    format          TEXT    NOT NULL,  -- rfc5424, rfc3164, phylax, fallback
    structured_data TEXT               -- raw RFC 5424 STRUCTURED-DATA
  );

  CREATE INDEX messages_received_at ON messages (received_at);
  CREATE INDEX messages_hostname_received_at ON messages (hostname, received_at);
  CREATE INDEX messages_severity_received_at ON messages (severity, received_at);

  CREATE VIRTUAL TABLE messages_fts USING fts5 (
    message, tag, hostname,
    content = 'messages',
    content_rowid = 'id',
    tokenize = 'unicode61'
  );

  CREATE TRIGGER messages_fts_insert AFTER INSERT ON messages BEGIN
    INSERT INTO messages_fts (rowid, message, tag, hostname)
    VALUES (new.id, new.message, new.tag, new.hostname);
  END;

  CREATE TRIGGER messages_fts_delete AFTER DELETE ON messages BEGIN
    INSERT INTO messages_fts (messages_fts, rowid, message, tag, hostname)
    VALUES ('delete', old.id, old.message, old.tag, old.hostname);
  END;

  CREATE TABLE hosts (
    hostname      TEXT PRIMARY KEY,
    sender        TEXT,              -- last sender address
    first_seen    INTEGER NOT NULL,  -- Unix ms UTC
    last_seen     INTEGER NOT NULL,  -- Unix ms UTC
    message_count INTEGER NOT NULL,  -- since first seen, not reduced by retention
    last_severity INTEGER
  ) WITHOUT ROWID;
  `,
];

export const SCHEMA_VERSION = MIGRATIONS.length;

/**
 * Prepare a connection for writing and bring the schema up to date.
 * @param {import('node:sqlite').DatabaseSync} db
 * @returns {{ from: number, to: number }} schema versions before and after
 */
export function migrate(db) {
  const applicationId = db.prepare('PRAGMA application_id').get().application_id;
  const from = db.prepare('PRAGMA user_version').get().user_version;
  const objectCount = db.prepare('SELECT count(*) AS c FROM sqlite_schema').get().c;
  const isNew = applicationId === 0 && from === 0 && objectCount === 0;

  if (!isNew && applicationId !== APPLICATION_ID) {
    throw new Error(
      `Database is not a Phylax message store (application_id ${applicationId}); refusing to modify it`,
    );
  }
  if (from > SCHEMA_VERSION) {
    throw new Error(
      `Database schema version ${from} is newer than this service supports (${SCHEMA_VERSION})`,
    );
  }

  if (isNew) {
    // Only effective while the file is still empty; callers that switch to WAL
    // must set it before that (see DatabaseWriter.start)
    db.exec('PRAGMA auto_vacuum = INCREMENTAL');
  }

  for (let version = from + 1; version <= SCHEMA_VERSION; version += 1) {
    db.exec('BEGIN IMMEDIATE');
    try {
      db.exec(MIGRATIONS[version - 1]);
      db.exec(`PRAGMA user_version = ${version}`);
      if (isNew && version === 1) {
        db.exec(`PRAGMA application_id = ${APPLICATION_ID}`);
      }
      db.exec('COMMIT');
    } catch (error) {
      db.exec('ROLLBACK');
      throw new Error(`Migration to schema version ${version} failed: ${error.message}`, {
        cause: error,
      });
    }
  }

  return { from, to: SCHEMA_VERSION };
}
