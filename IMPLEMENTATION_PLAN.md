# Go Service Port - Implementation Plan

## Phase 0: Tests & Preparation

### Objectives
- Generate golden corpus from Node.js implementation (parser test cases)
- Extend contract tests (all aspects of section 3 in the design document)
- Introduce `LOG_FORMAT` (rename `NODE_ENV` → `LOG_FORMAT`)
- Prepare test infrastructure for matrix testing

### Tasks

#### 1. Golden Corpus Generator
- Raw datagrams (as received, with control characters, invalid UTF-8, multi-line messages)
- For each datagram: expected output line (standard + extended) + parsed JSON fields
- Generated from Node.js implementation, reviewed and committed
- Fixed reception time and TZ for reproducibility

#### 2. Extend Contract Tests
- File rotation (size, midnight)
- ZIP archiving and contents
- Retention by age
- Database schema and contents
- Health endpoint JSON (status, checks, thresholds)
- Metrics (names, types, labels)
- Heartbeat UDP payload
- Exit codes and shutdown order

#### 3. Introduce LOG_FORMAT
- Rename `NODE_ENV` → `LOG_FORMAT`
- Values: `json` (default), `text`
- Deprecation warning if `NODE_ENV` is set
- Update Compose files and documentation
- Same implementation in Node.js and (later) Go

#### 4. Test Infrastructure
- `PHYLAX_SERVICE_COMMAND` variable for process start
- `PHYLAX_TEST_NOW_OFFSET` for fake clock (rotation, retention, timestamps)
- CI matrix: test both implementations in parallel
- Corpus test entry point for both implementations

### Status
Ready to start - Phase 0 is independent and valuable even without continuing the port
