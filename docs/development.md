# Development

## Requirements

- Node.js 26 or newer (see `engines` in `package.json`)
- npm
- Docker with Buildx (only for building images)
- `nc` (netcat) or Python for sending test messages

## Local Setup

```bash
git clone https://github.com/Noschvie/phylax-syslog-service.git
cd phylax-syslog-service
git switch development
npm ci

cp .env.example .env
# set SYSLOG_PORT=5514 (514 needs root outside a container)
# set SYSLOG_LOG_DIR=./logs

npm run dev       # nodemon, restarts on file changes
```

For readable service logs instead of JSON, also set `NODE_ENV=development` and `LOG_LEVEL=debug` in `.env`.

## Sending Test Messages

```bash
# RFC 3164
echo "<14>Nov 30 21:00:00 server01 TestApp: Hello" | nc -u -w1 127.0.0.1 5514

# RFC 5424
echo "<134>1 2026-11-30T21:00:00.000+01:00 server01 TestApp - - - Hello" | nc -u -w1 127.0.0.1 5514

# Phylax ISO format
echo "<14>2026-11-30 21:00:00,123 server01 TestApp: Hello" | nc -u -w1 127.0.0.1 5514

# 100 messages
for i in $(seq 1 100); do
  echo "<14>Nov 30 21:00:00 server01 TestApp: Message $i" | nc -u -w0 127.0.0.1 5514
done
```

Without netcat:

```bash
python3 -c "import socket; socket.socket(socket.AF_INET, socket.SOCK_DGRAM).sendto(b'<14>Nov 30 21:00:00 server01 TestApp: Hello', ('127.0.0.1', 5514))"
```

The lines appear in `<SYSLOG_LOG_DIR>/server01.log` after the next flush (`SYSLOG_FLUSH_INTERVAL`, default 5 s).

## npm Scripts

| Script | Description |
| --- | --- |
| `npm start` | Start the service |
| `npm run dev` | Start with nodemon (auto-restart) |
| `npm test` | All tests with coverage |
| `npm run test:unit` | Unit tests (config, `.env` loading, retention, logger, manager, parser, work queue) with coverage |
| `npm run test:integration` | Integration tests: UDP service on port 5514 with real messages; the complete service in a child process (shutdown, exit codes) |
| `npm run test:watch` | Jest watch mode |
| `npm run test:coverage` | Coverage as text report |
| `npm run lint` / `lint:fix` | ESLint for the whole repository (code quality) |
| `npm run format` / `format:check` | Prettier for the whole repository (formatting) |
| `npm run fixture:db` | Write the contract fixture database `build/fixture/syslog.db` (see [database.md](database.md#contract-fixture)) |
| `npm run healthcheck` | Query `http://127.0.0.1:${HEALTH_PORT:-8091}/health` of a locally running service (exit code 0 or 1) |
| `npm run docker:build` | Build a local image `phylax-syslog:latest` |
| `npm run docker:run` / `docker:logs` / `docker:stop` | Build and run service and viewer from this checkout (`docker-compose_dev.yml`, profile `viewer`) |

Tests use port 5514 (set in `test/jest.globalSetup.js`) and temporary directories.

## Project Structure

```
phylax-syslog-service/
├── src/
│   ├── index.js                 # Entry point, shutdown
│   ├── config.js                # Environment configuration and validation
│   ├── httpServer.js            # GET /health, GET /metrics
│   ├── health.js                # Health checks
│   ├── metrics.js               # Metric definitions
│   ├── heartbeat/
│   │   └── heartbeatSender.js   # Optional UDP heartbeat
│   ├── syslog/
│   │   ├── syslogService.js     # UDP listener
│   │   ├── syslogMessage.js     # Parser and line formatting
│   │   ├── syslogManager.js     # Routing to per-host loggers
│   │   ├── syslogLogger.js      # Buffering, writing, rotation
│   │   ├── logZipper.js         # ZIP compression
│   │   └── logRetention.js      # Deletes expired files
│   ├── db/
│   │   ├── schema.js            # Database schema and migrations
│   │   └── databaseWriter.js    # Batched writes, hosts, database retention
│   └── utils/
│       ├── env.js               # Loads .env before anything else
│       ├── logger.js            # pino setup
│       ├── metricsRegistry.js   # Counters, gauges, summaries, Prometheus format
│       ├── version.js           # APP_VERSION
│       └── workQueue.js         # Sequential async task queue
├── test/                        # Jest tests (*.test.js), helpers/ to start the service
├── scripts/
│   ├── create-fixture-db.js     # Contract fixture database for the viewer
│   └── update-changelog-for-release.js
├── viewer/                      # Phylax Syslog Viewer (Go), see viewer/README.md
├── docs/                        # Detailed documentation
├── .github/                     # Workflows, Dependabot
├── Dockerfile
├── docker-compose.yml           # Operation: pre-built images (IMAGE_TAG)
├── docker-compose_dev.yml       # Development: builds both images from source
├── .env.example
├── CHANGELOG.md
└── LICENSE
```

How the components work together: [architecture.md](architecture.md).

## Code Style

- ES modules (`"type": "module"`), Node.js built-ins without the `node:` prefix are fine
- **Prettier owns the formatting** (`.prettierrc`: 2 spaces, single quotes, semicolons, trailing commas, 100 characters per line). Run `npm run format` before committing; CI fails on unformatted files.
- **ESLint checks code quality only** (`eslint.config.js`: recommended rules, unused variables, unused disable directives). `eslint-config-prettier` switches off all rules that would conflict with Prettier. `src/`, `test/` (with Jest globals), `scripts/` and the config files are linted.
- Formatting-only commits are listed in `.git-blame-ignore-revs`; GitHub hides them in the blame view. Locally: `git config blame.ignoreRevsFile .git-blame-ignore-revs`.
- Service logs through pino with the object first: `logger.info({ count }, 'Message')`; errors as `logger.error({ err: error }, 'What failed')`
- New source files start with the SPDX header:

  ```js
  // SPDX-FileCopyrightText: 2026 Noschvie
  // SPDX-License-Identifier: AGPL-3.0-or-later
  ```

## Branches and Pull Requests

- `development` is the integration branch, `main` only receives releases.
- Work on a feature branch (`fix/...`, `feat/...`, `docs/...`) and open a pull request against `development`.
- Commit messages in imperative mood (`Fix rotation file name`, not `Fixed ...`).
- Add an entry to the `Unreleased` section of `CHANGELOG.md` (`Added`, `Changed`, `Fixed`, `Security`). Keep the heading exactly as `Unreleased` with a `----------` underline; the release script looks for it.
- Dependabot opens weekly PRs for npm, the Docker base image and GitHub Actions; minor and patch npm updates are grouped.

## CI/CD

| Workflow | Trigger | What it does |
| --- | --- | --- |
| `test.yml` | push / PR to `main`, `development` | Service: `npm ci`, lint, format check, unit tests, integration tests (Node 26). Viewer: fixture database, `go mod tidy -diff`, generated templates, `gofmt`, `go vet`, `go test -race`, build |
| `docker-build.yml` | push to `main`, `development`, tags `v*`; PRs (build only) | Multi-arch build of both images (`phylax-syslog-service`, `phylax-syslog-viewer`), push to GHCR with SBOM and provenance |
| `create-release.yml` | manual | Release process, see below |
| `cleanup-ghcr.yml` | manual | Deletes `sha-*` image versions of both packages; keeps `latest`, `main`, `development` and `v*` |

## Release Process

Releases use date-based versions `vYYYY.MM.DD`. A further release on the same day gets a sequence number: `vYYYY.MM.DD.1`, `.2`, …

1. Make sure everything for the release is merged into `development`, CI is green, and the changes are listed under `Unreleased` in `CHANGELOG.md`.
2. Run **Actions → Create Release → Run workflow** with the version, e.g. `v2026.12.01`.

The workflow stops right away if the version format is invalid or the tag already exists.

The workflow then

1. inserts the release date (with sequence number, if any) as a heading below `Unreleased` in `CHANGELOG.md`, so the collected entries become the release section and an empty `Unreleased` stays on top, and commits this on `development`,
2. merges `development` into `main`,
3. creates and pushes the tag,
4. merges `main` back into `development`,
5. creates the GitHub release with a link to the changelog,
6. starts the **Docker Build** workflow for the tag, `main` and `development`.

Step 6 is needed because pushes made with the workflow's `GITHUB_TOKEN` do not trigger other workflows. Without it, no images are built for releases. If a build has to be repeated, run **Actions → Docker Build & Push → Run workflow** and pick the tag or branch.
