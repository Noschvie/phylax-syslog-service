# Roadmap

Open issues and planned features. Completed work is recorded in [CHANGELOG.md](../CHANGELOG.md).

## Known Issues

- [ ] **Trailing newlines and multi-line messages** produce empty or broken lines in the log files.
- [ ] **Exit code on fatal errors:** after an uncaught exception the process exits with code 0; it should be 1. Shutdown can run twice if two signals arrive.
- [ ] **Unbounded number of loggers:** every new hostname creates a logger and a file that are never released. Anyone who can reach UDP 514 can create arbitrarily many with spoofed hostnames. Needs a limit and idle eviction.
- [ ] **`npm run format` conflicts with ESLint:** Prettier writes `async () =>`, the ESLint rule `space-before-function-paren: never` requires `async() =>`. One of the two needs to give way.
- [ ] **ESLint does not cover `test/`** (Jest globals are not configured).

## Planned

### Operations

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
- [ ] Parser tests for trailing newlines and multi-line messages
- [ ] Load test (messages per second on a Raspberry Pi)
