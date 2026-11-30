# Roadmap

Open issues and planned features. Completed work is recorded in [CHANGELOG.md](../CHANGELOG.md).

## Known Issues

- [ ] **UDP receive buffer is reduced by the default setting:** `SYSLOG_UDP_BUFFER_SIZE=81920` sets the socket receive buffer to about 160 KB (the kernel doubles the value), which is less than the Linux default of about 208 KB. In a burst test with 2,000 messages, 513 arrived with the default and 1,844 with 1 MB. The default should be raised (the kernel caps it at `net.core.rmem_max`) and the documentation should mention `rmem_max`.

## Planned

### Operations

- [ ] Delay checks: warn when message timestamps lag behind reception, with a list of hosts to exclude (the former `SYSLOG_MAX_PROCESSING_DELAY`, `SYSLOG_MAX_RECEPTION_DELAY`, `SYSLOG_NO_DELAY_CHECK_LOGGERS` were removed until this is implemented)
- [ ] Day-switch grace period for late messages of the previous day (formerly `SYSLOG_DAY_SWITCH_MESSAGE_DELAY`)

### Web GUI

Read-only web GUI in its own container, in the look and feel of TasmoFleet and the PMSS API Tester. Design and phases: [design/viewer-design-v0.2.md](design/viewer-design-v0.2.md).

- [x] Phase 1: SQLite database writer in the service, in addition to the files ([database.md](database.md))
- [ ] Phase 2: Phylax Syslog Viewer skeleton in `viewer/` (Go, templ, HTMX), overview and message list
- [ ] Phase 3: message detail, live view (SSE), host list
- [ ] Phase 4: Keycloak sign-in, security headers, browser tests

### Tests

- [ ] Tests for `HeartbeatSender` and `LogZipper`
- [ ] Load test (messages per second on a Raspberry Pi)
