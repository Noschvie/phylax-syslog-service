# SPDX-FileCopyrightText: 2026 Noschvie
# SPDX-License-Identifier: AGPL-3.0-or-later

# Pinned environment for the visual regression tests (same Playwright
# version as package.json). Build and run from the repository root:
#   docker build -t phylax-viewer-e2e -f viewer/e2e/Dockerfile viewer/e2e
#   docker run --rm --ipc=host --user "$(id -u):$(id -g)" -v "$PWD":/work phylax-viewer-e2e
# Append --update-snapshots to write new baselines into
# viewer/e2e/visual.spec.js-snapshots/ (commit them).
FROM golang:1.26.0-bookworm AS go
FROM node:26-bookworm-slim AS node
FROM mcr.microsoft.com/playwright:v1.56.1-noble
COPY --from=go /usr/local/go /usr/local/go
# Node 26 for npm in the repository root (npm ci); the fixture database is
# written with Go (npm run fixture:db runs service/cmd/create-fixture-db).
COPY --from=node /usr/local/bin/node /usr/local/bin/node
ENV PATH="/usr/local/go/bin:${PATH}" \
    NODE_PATH=/opt/e2e/node_modules \
    E2E_VISUAL_CONTAINER=1 \
    TZ=UTC
WORKDIR /opt/e2e
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund
# HOME in /tmp: with --user the host's UID has no home in the image, and
# npm (cache), Go (module and build cache) and the browsers write there.
# Set only after the build step above, so its npm cache stays in /root and
# /tmp holds no root-owned files the host user could not write to.
ENV HOME=/tmp
WORKDIR /work
# The repository is mounted at /work: write the fixture database, then run
# the visual project. Arguments of "docker run" are passed to Playwright.
ENTRYPOINT ["sh", "-c", "npm ci --no-audit --no-fund && npm run fixture:db && cd viewer/e2e && node /opt/e2e/node_modules/@playwright/test/cli.js test --project='visual-*' \"$@\"", "--"]
