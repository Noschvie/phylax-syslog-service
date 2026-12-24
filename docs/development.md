# Development

## Requirements

- Go 1.26 or newer (service and viewer)
- Node.js 26 and npm, only for the tooling: contract tests (Jest), ESLint, Prettier, release script
- Docker with Buildx (only for building images)
- `nc` (netcat) or Python for sending test messages

## Local Setup

```bash
git clone https://github.com/Noschvie/phylax-syslog-service.git
cd phylax-syslog-service
npm ci                    # tooling only

cp .env.example service/.env
# in service/.env: SYSLOG_PORT=5514 (514 needs root outside a container),
# SYSLOG_LOG_DIR=./logs, LOG_FORMAT=text, LOG_LEVEL=debug

cd service
go run ./cmd/phylax-syslog-service
```

The service reads `.env` from its working directory. Variables set in the environment win.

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

## Tests

| Command | What it checks |
| --- | --- |
| `cd service && go test -race ./...` | Unit tests of all packages, including the **golden corpus** (`internal/message/corpus_test.go`: every datagram in `test/contract/corpus` parsed and formatted exactly like the Node.js reference) and the contract fixture |
| `npm run test:contract` | Builds `service/phylax-syslog-service` and runs the **contract tests** (`test/contract/process.test.js`): the binary as a black box over UDP and HTTP (formats, rotation, ZIP, retention, logger limits, health, metrics, heartbeat, shutdown, exit codes). `PHYLAX_SERVICE_COMMAND` runs them against another binary. |
| `cd viewer && go test -race ./...` | Viewer tests; they read the contract fixture (`npm run fixture:db` first) |

The contract tests and the corpus were recorded with the Node.js implementation, the reference before the switch to Go. A change in behaviour shows up there first; update them only deliberately (see `test/contract/corpus/README.md`).

## npm Scripts

| Script | Description |
| --- | --- |
| `npm test` / `npm run test:contract` | Build the service binary and run the contract tests |
| `npm run build:service` | Build `service/phylax-syslog-service` |
| `npm run lint` / `lint:fix` | ESLint for the JavaScript in the repository (tests, scripts, config) |
| `npm run format` / `format:check` | Prettier for the whole repository (formatting) |
| `npm run fixture:db` | Write the contract fixture database `build/fixture/syslog.db` (see [database.md](database.md#contract-fixture)) |
| `npm run docker:run` / `docker:logs` / `docker:stop` | Build and run service and viewer from this checkout (`docker-compose_dev.yml`, profile `viewer`) |

## Project Structure

```
phylax-syslog-service/
├── service/                     # Syslog service (Go), see architecture.md
│   ├── cmd/
│   │   ├── phylax-syslog-service/   # Entry point, shutdown, healthcheck subcommand
│   │   └── create-fixture-db/       # Contract fixture database for the viewer
│   ├── internal/
│   │   ├── config/              # Environment, .env, validation
│   │   ├── logging/             # Service logs (log/slog)
│   │   ├── receiver/            # UDP listener, socket statistics
│   │   ├── message/             # Parser and line formatting, golden corpus test
│   │   ├── dispatcher/          # Routing to file and database writer
│   │   ├── writer/              # Per-host loggers, rotation, compression
│   │   ├── retention/           # Deletes expired files
│   │   ├── database/            # Batched writes, schema, database retention
│   │   ├── health/              # Health checks
│   │   ├── metrics/             # Metric definitions
│   │   ├── httpapi/             # GET /health, GET /metrics
│   │   ├── heartbeat/           # Optional UDP heartbeat
│   │   ├── schedule/            # Daily job times
│   │   └── fixture/             # Fixture content
│   └── Dockerfile
├── viewer/                      # Phylax Syslog Viewer (Go), see viewer/README.md
├── test/
│   ├── contract/                # Contract tests (Jest) and the golden corpus
│   └── helpers/                 # Starts the service binary for the tests
├── scripts/
│   └── update-changelog-for-release.js
├── docs/                        # Detailed documentation; go-port/ holds the port's working documents
├── .github/                     # Workflows, Dependabot
├── docker-compose.yml           # Operation: pre-built images (IMAGE_TAG)
├── docker-compose_dev.yml       # Development: builds both images from source
├── .env.example
├── CHANGELOG.md
└── LICENSE
```

How the components work together: [architecture.md](architecture.md).

## Code Style

- **Go:** `gofmt` (CI fails on unformatted files), `go vet`, `go mod tidy`. Service logs through `log/slog` with key-value pairs: `logger.Info("Message", logging.Any("count", n))`.
- **JavaScript** (tests, scripts): **Prettier owns the formatting** (`.prettierrc`: 2 spaces, single quotes, semicolons, trailing commas, 100 characters per line), **ESLint checks code quality only** (`eslint.config.js`). Run `npm run format` before committing; CI fails on unformatted files.
- Formatting-only commits are listed in `.git-blame-ignore-revs`; GitHub hides them in the blame view. Locally: `git config blame.ignoreRevsFile .git-blame-ignore-revs`.
- New source files start with the SPDX header:

  ```go
  // SPDX-FileCopyrightText: 2026 Noschvie
  // SPDX-License-Identifier: AGPL-3.0-or-later
  ```

## Branches and Pull Requests

- `main` is the only permanent branch. It holds the current state; releases are the tags `vYYYY.MM.DD[.N]`.
- Work on a feature branch (`fix/...`, `feat/...`, `docs/...`) and open a pull request against `main`.
- Commit messages in imperative mood (`Fix rotation file name`, not `Fixed ...`).
- Add an entry to the `Unreleased` section of `CHANGELOG.md` (`Added`, `Changed`, `Fixed`, `Security`). Keep the heading exactly as `Unreleased` with a `----------` underline; the release script looks for it.
- Dependabot opens weekly PRs for the Go modules (`service/`, `viewer/`), the Docker base images, the npm tooling and GitHub Actions; minor and patch updates are grouped.

## CI/CD

| Workflow | Trigger | What it does |
| --- | --- | --- |
| `test.yml` | push to `main`, `feature/**`; PR to `main` | Service: lint and format check of the JavaScript, `go mod tidy -diff`, `gofmt`, `go vet`, `go test -race`, contract tests, Docker build. Viewer: fixture database, `go mod tidy -diff`, generated templates, `gofmt`, `go vet`, `go test -race`, build, browser tests |
| `docker-build.yml` | push to `main`, `feature/**`, tags `v*`; PRs to `main` (build only) | Multi-arch build of both images (`phylax-syslog-service`, `phylax-syslog-viewer`), push to GHCR with SBOM and provenance. `latest` is only set by release tags |
| `create-release.yml` | manual | Release process, see below |
| `cleanup-ghcr.yml` | manual | Deletes `sha-*` image versions of both packages; keeps all other tags (`latest`, `main`, releases) |

## Release Process

Releases use date-based versions `vYYYY.MM.DD`. A further release on the same day gets a sequence number: `vYYYY.MM.DD.1`, `.2`, …

1. Make sure everything for the release is merged into `main`, CI is green, and the changes are listed under `Unreleased` in `CHANGELOG.md`.
2. Run **Actions → Create Release → Run workflow** with the version, e.g. `v2026.12.01`.

The workflow stops right away if the version format is invalid or the tag already exists.

The workflow then

1. inserts the release date (with sequence number, if any) as a heading below `Unreleased` in `CHANGELOG.md`, so the collected entries become the release section and an empty `Unreleased` stays on top, and commits this on `main`,
2. creates and pushes the tag,
3. creates the GitHub release with a link to the changelog,
4. starts the **Docker Build** workflow for the tag and `main`.

Step 4 is needed because pushes made with the workflow's `GITHUB_TOKEN` do not trigger other workflows. Without it, no images are built for releases. If a build has to be repeated, run **Actions → Docker Build & Push → Run workflow** and pick the tag or branch. A build of a release tag also sets `latest`, so only repeat the newest release this way.
