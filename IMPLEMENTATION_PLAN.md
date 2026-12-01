# Go Service Port - Implementation Plan

---

## Phase 0: Tests & Preparation
**Status:** ✅ **COMPLETED** (8 commits, see PHASE_0_REPORT.md)

### Tasks
- [x] Golden Corpus Generator (23 test cases from Node.js)
- [x] Extend Contract Tests (framework for black-box validation)
- [x] Introduce LOG_FORMAT (NODE_ENV → LOG_FORMAT with deprecation)
- [x] Test Infrastructure (PHYLAX_SERVICE_COMMAND, PHYLAX_TEST_NOW_OFFSET support)

**Commits:** 8503fc2, 03098d1, 2150e30  
**Files:** test/contract/corpus.{generator,test}.js, .env.example, docker-compose*.yml

---

## Phase 1: Go Service Skeleton
**Status:** ✅ **COMPLETED** (1 commit + build, see PHASE_1_STATUS.md)

### Tasks
- [x] Configuration (service/internal/config/config.go — same 20+ vars as Node.js)
- [x] Logging (service/internal/logging/logger.go — log/slog with json/text)
- [x] Parser (service/internal/message/message.go — RFC 5424/3164/Phylax ISO)
- [x] HTTP API (service/internal/httpapi/server.go — /health, /metrics)
- [x] Entry Point (service/cmd/phylax-syslog-service/main.go)
- [x] Build & Test (phylax-syslog-service.exe 4.3 MB, Go 1.23)

**Commits:** e07d821, 846c68a  
**Files:** service/** (cmd, internal/*, go.mod, go.sum)

---

## Phase 2: Extended Contract Tests
**Status:** ✅ **COMPLETED** (1 commit, see PHASE_2_STATUS.md)

### Tasks
- [x] Black-Box Process Tests (14 comprehensive tests for both implementations)
- [x] Matrix Test Runner (run-both.js detects and tests Node.js + Go)
- [x] Service Helper Enhancement (auto-detect Go binary or fall back to Node.js)
- [x] Contract Test Validation (all 23 corpus tests pass for both)

**Commits:** 4102819  
**Files:** test/contract/process.test.js, run-both.js; test/helpers/service.js updated

---

## Phase 3: Dispatcher & Writer
**Status:** 🟢 **PHASE 3 - 70% COMPLETE** (3 commits, file writer working)

### Tasks
- [x] UDP Receiver (service/internal/receiver/receiver.go)
  - [x] Listen on SYSLOG_PORT for incoming datagrams
  - [x] Parse incoming datagrams
  - [x] Handle PHYLAX_TEST_NOW_OFFSET for fake clock in tests
- [x] Signal Handling (SIGTERM/SIGINT in main.go)
  - [x] Graceful shutdown with context cancellation
  - [x] Close all goroutines in order
- [x] Service Loop (coordinate receiver, dispatcher, HTTP server)
- [x] Dispatcher (message routing, state management)
  - [x] Route to logger, database writer (placeholder)
- [x] File Writer (service/internal/writer/file_writer.go) — **IMPLEMENTED**
  - [x] Write per-hostname log files
  - [x] File rotation by size (SyslogFileSizeLimit)
  - [x] File rotation by date (midnight boundary)
  - [x] ZIP compression of rotated files (async queue)
  - [x] Periodic flushing with fsync()

**Deliverables:**
- UDP receiver operational, messages parsed and routed
- Signal handling with graceful shutdown
- HTTP server integrated into service loop
- File writer with rotation and compression
- Build succeeds: 10.8 MB binary
- **Test Status:** 5/14 contract tests passing (file rotation working, compression working)
- **Known Issues:** Message format validation, health/metrics endpoints, exit codes on Windows

---

## Phase 4: Database & Completion
**Status:** ⏳ **NOT STARTED**

### Tasks
- [ ] ZIP Archiver (service/internal/zipper/zipper.go)
  - [ ] Work queue for compressing rotated files
  - [ ] Match Node.js archiver behavior
- [ ] Database Writer (service/internal/dbwriter/db_writer.go)
  - [ ] SQLite connection pool
  - [ ] Batch inserts (same SQL as Node.js)
  - [ ] Heartbeat UDP sender (HEARTBEAT_UDP_ADDR:HEARTBEAT_UDP_PORT)
- [ ] Metrics Collector (service/internal/metrics/metrics.go)
  - [ ] Message counts, bytes, errors
  - [ ] Rotation counts, file sizes
  - [ ] /metrics endpoint compliance
- [ ] Health Checks (service/internal/health/health.go)
  - [ ] Database connectivity
  - [ ] Receiver status
  - [ ] File writer status

**Deliverables:**
- All 14 contract tests pass for Go
- Database schema identical to Node.js
- Metrics output format identical

---

## Phase 5: Validation & Switch
**Status:** ⏳ **NOT STARTED**

### Tasks
- [ ] Dockerfile (multi-stage, distroless, cross-compile arm64)
- [ ] GitHub Actions CI (build + test both implementations)
- [ ] Real Traffic Replay
  - [ ] Dump 24 hours of live syslog
  - [ ] Replay to both implementations
  - [ ] Compare all outputs (logs, metrics, database)
- [ ] Performance Testing (memory, CPU, latency)
- [ ] Switch Production (cut over to Go image)

**Deliverables:**
- Zero differences between Node.js and Go outputs
- Go image in GitHub Container Registry
- Production deployment plan

---

## Progress Summary

| Phase | Status | Commits | % Complete |
|-------|--------|---------|-----------|
| 0 | ✅ DONE | 8 | 100% |
| 1 | ✅ DONE | 2 | 100% |
| 2 | ✅ DONE | 1 | 100% |
| 3 | 🟡 IN PROGRESS | 1 | 60% |
| 4 | ⏳ TODO | — | 0% |
| 5 | ⏳ TODO | — | 0% |
| **Total** | | **12** | **55%** |

**Current Branch:** `feature/go-port-phase0`  
**Last Commit:** 8ac8c9c (Phase 3 UDP receiver and signal handling)  
**Next:** Phase 3 Continuation - File Writer & Contract Test Validation
