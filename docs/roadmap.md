# Roadmap

Open issues and planned features. Completed work is recorded in [CHANGELOG.md](../CHANGELOG.md).

## Known Issues

None at the moment. Please report problems as GitHub issues.

## Planned

### Operations

- [ ] Delay checks: warn when message timestamps lag behind reception, with a list of hosts to exclude (the former `SYSLOG_MAX_PROCESSING_DELAY`, `SYSLOG_MAX_RECEPTION_DELAY`, `SYSLOG_NO_DELAY_CHECK_LOGGERS` were removed until this is implemented)
- [ ] Day-switch grace period for late messages of the previous day (formerly `SYSLOG_DAY_SWITCH_MESSAGE_DELAY`)

### Web GUI

Read-only web GUI in its own container, in the look and feel of TasmoFleet and the PMSS API Tester. Design and phases: [design/viewer-design-v0.2.md](design/viewer-design-v0.2.md).

- [x] Phase 1: SQLite database writer in the service, in addition to the files ([database.md](database.md))
- [x] Phase 2: Phylax Syslog Viewer skeleton in `viewer/` (Go, templ, HTMX), overview and message list, security headers ([viewer/README.md](../viewer/README.md))
- [x] Phase 3: message detail, live view (SSE), host list
- [x] Phase 4: Keycloak sign-in (client role `syslog-viewer`), browser tests

### Port of the service to Go

Design: [design/service-go-design-v0.2.md](design/service-go-design-v0.2.md) (decisions D1 and D6 taken, D2 to D5 proposed)

- [ ] Phase 0: golden corpus and contract tests against the Node.js service
- [ ] Phase 1: Go skeleton, receiver, parser and formatter
- [ ] Phase 2: files (rotation, limit, ZIP, retention, shutdown)
- [ ] Phase 3: database, heartbeat, health and metrics
- [ ] Phase 4: preview image, replay of real traffic, measurements
- [ ] Phase 5: switch and removal of the Node.js implementation

### Tests

- [ ] Tests for `HeartbeatSender` and `LogZipper`
- [ ] Load test (messages per second on a Raspberry Pi)
