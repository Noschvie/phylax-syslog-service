# Roadmap

Open issues and planned features. Completed work is recorded in [CHANGELOG.md](../CHANGELOG.md).

## Known Issues

- [ ] **`.env` does not set `LOG_LEVEL` / `NODE_ENV` for local runs.** `src/utils/logger.js` creates the pino instance before `src/config.js` calls `dotenv.config()`. Fix: load dotenv in `logger.js` (or in a module imported first by `index.js`). Docker is not affected.
- [ ] **Default log directory points outside the project.** Without `SYSLOG_LOG_DIR`, `config.js` uses `path.join(__dirname, '../../logs')`, i.e. a `logs/` directory next to the project. Should be `'../logs'`.
- [ ] **`.env.example` uses `SYSLOG_LOG_DIR=./logs`**, which is wrong for Docker (see [configuration.md](configuration.md#typical-env-files)).
- [ ] **Parser: RFC 5424 timestamps with `Z`** (UTC) are not recognized and fall back to the raw format.
- [ ] **Parser: RFC 5424 offsets with minutes** below zero (e.g. `-03:30`) are converted with a wrong sign for the minutes. `new Date(isoString)` handles offsets correctly and can replace the manual calculation.
- [ ] **Parser: RFC 5424 structured data with spaces** (`[id@1 a="1" b="2"]`) is split at the spaces, parts end up in the message text. Multiple spaces in the message are collapsed.
- [ ] **Trailing newlines and multi-line messages** produce empty or broken lines in the log files.
- [ ] **Exit code on fatal errors:** after an uncaught exception the process exits with code 0; it should be 1. Shutdown can run twice if two signals arrive.
- [ ] **Unbounded number of loggers:** every new hostname creates a logger and a file that are never released. Anyone who can reach UDP 514 can create arbitrarily many with spoofed hostnames. Needs a limit and idle eviction.
- [ ] **`npm run format` conflicts with ESLint:** Prettier writes `async () =>`, the ESLint rule `space-before-function-paren: never` requires `async() =>`. One of the two needs to give way.
- [ ] **ESLint does not cover `test/`** (Jest globals are not configured).

## Planned

### Operations

- [ ] Retention: delete archives older than `SYSLOG_LOG_RETENTION_DAYS` (daily job, `node-cron` is already a dependency)
- [ ] Delay checks: warn when message timestamps lag behind reception (`SYSLOG_MAX_PROCESSING_DELAY`, `SYSLOG_MAX_RECEPTION_DELAY`, `SYSLOG_NO_DELAY_CHECK_LOGGERS`)
- [ ] Day-switch grace period for late messages of the previous day (`SYSLOG_DAY_SWITCH_MESSAGE_DELAY`)
- [ ] Remove reserved variables that will not be implemented, and the unused dependencies `ini` and `supertest`
- [ ] Health endpoint: configurable port, report flush and compression state, not only the socket
- [ ] Metrics: messages per second, active loggers, queue depth, rotation and compression durations

### Docker

- [ ] `USER` instruction in the Dockerfile (the image creates `appuser` but does not switch to it; currently only Compose sets the user)
- [ ] Health check with Node.js `fetch` instead of `curl`, then remove `curl` from the image
- [ ] Remove `chmod 777` on the log directory

### Web GUI

- [ ] Database writer (SQLite or TimescaleDB) in addition to or instead of the file writer
- [ ] REST API for querying messages
- [ ] WebSocket for live messages in the frontend

### Tests

- [ ] Tests for `index.js` (startup, shutdown, health endpoint), `HeartbeatSender` and `LogZipper`
- [ ] Parser tests for the known issues above
- [ ] Load test (messages per second on a Raspberry Pi)
