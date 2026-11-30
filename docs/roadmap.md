# Roadmap

Open issues and planned features. Completed work is recorded in [CHANGELOG.md](../CHANGELOG.md).

## Known Issues

None at the moment. Please report problems as GitHub issues.

## Planned

### Operations

- [ ] Delay checks: warn when message timestamps lag behind reception (`SYSLOG_MAX_PROCESSING_DELAY`, `SYSLOG_MAX_RECEPTION_DELAY`, `SYSLOG_NO_DELAY_CHECK_LOGGERS`)
- [ ] Day-switch grace period for late messages of the previous day (`SYSLOG_DAY_SWITCH_MESSAGE_DELAY`)
- [ ] Remove reserved variables that will not be implemented, and the unused dependencies `ini` and `supertest`
- [ ] Health endpoint: configurable port, report flush and compression state, not only the socket
- [ ] Metrics: messages per second, active loggers, queue depth, rotation and compression durations

### Web GUI

- [ ] Database writer (SQLite or TimescaleDB) in addition to or instead of the file writer
- [ ] REST API for querying messages
- [ ] WebSocket for live messages in the frontend

### Tests

- [ ] Tests for the health endpoint, `HeartbeatSender` and `LogZipper`
- [ ] Load test (messages per second on a Raspberry Pi)
