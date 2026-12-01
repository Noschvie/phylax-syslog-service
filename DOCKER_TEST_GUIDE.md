# Docker Testing Guide für feature/go-port-phase0 Branch

## 🐳 Automated Docker Testing via GitHub Actions

### Schritt 1: GitHub Actions überwachen

Gehen Sie zu: https://github.com/Noschvie/phylax-syslog-service/actions

**Workflow-Jobs:**
1. `test-nodejs` - ESLint, Prettier, Unit Tests, Integration Tests
2. `test-go-service` - Go Format, Vet, Unit Tests, Build
3. `build-docker` - Docker Multi-Platform Build (depends on test-go-service)
4. `viewer` - Viewer Component Tests
5. `viewer-e2e` - E2E Tests (depends on viewer)

### Schritt 2: Docker Image Building

Der `build-docker` Job:
- Triggt nur wenn `test-go-service` erfolgreich ist ✅
- Nutzt `docker/build-push-action@v5`
- Baut mit `service/Dockerfile`
- Context: `./service`
- Output: `phylax-syslog-service:test` (nur gebaut, nicht gepusht – das macht `docker-build.yml`)
- Build Arg `VERSION`: Branch + SHA

### Schritt 3: Image Details

**Base Image:** `gcr.io/distroless/static-debian13:nonroot`
- Kein Shell, kein Package Manager, enthält `/usr/share/zoneinfo` (TZ)
- Läuft als UID/GID 1000 (wie das Node.js-Image, passend zu `USER_ID`/`GROUP_ID` der Compose-Files)

**Build Stage:** `golang:1.27.1-alpine`
- Cross-Compile auf der Build-Plattform (amd64/arm64 ohne QEMU-Emulation)
- `CGO_ENABLED=0` – möglich, weil der SQLite-Treiber `modernc.org/sqlite` reines Go ist (wie im Viewer)
- `-trimpath -ldflags="-s -w -X main.Version=…"`

**Exposed Ports:**
- 514/udp – Syslog receiver
- 8091/tcp – Health/Metrics API

**Health Check:**
```bash
/phylax-syslog-service healthcheck   # GET http://127.0.0.1:$HEALTH_PORT/health, Exit 0 bei 200
# Interval: 30s, Timeout: 5s, Retries: 3
```

### Schritt 3a: Test mit docker-compose.yml

`docker-build.yml` veröffentlicht das Go-Image als `ghcr.io/noschvie/phylax-syslog-service`
mit dem Branch-Namen als Tag. In `.env` genügt daher:

```bash
IMAGE_TAG=feature-go-port-phase0
```

```bash
docker compose pull && docker compose --profile viewer up -d
```

`IMAGE_TAG` gilt für Service **und** Viewer; der Viewer wird für den Feature-Branch ebenfalls gebaut.

### Schritt 4: Lokales Testing (wenn Docker vorhanden)

```bash
# 1. Build the Docker image
docker build -t phylax-syslog-service:dev \
  --build-arg VERSION=dev-$(git rev-parse --short HEAD) \
  ./service

# 2. Run the container (HEALTH_HOST=0.0.0.0, sonst ist 8091 nur im Container erreichbar)
docker run -d \
  --name phylax-test \
  -e HEALTH_HOST=0.0.0.0 \
  -p 514:514/udp \
  -p 8091:8091/tcp \
  -e LOG_FORMAT=json \
  -e LOG_LEVEL=info \
  -e SYSLOG_DB_ENABLED=true \
  phylax-syslog-service:dev

# 3. Test health endpoint
curl http://localhost:8091/health

# 4. Test metrics endpoint
curl http://localhost:8091/metrics

# 5. Send test syslog message
echo "<134>2026-12-01T12:00:00.000Z hostname test-service: hello world" | nc -u localhost 514

# 6. Check logs
docker logs phylax-test

# 7. Check database (if persisted)
docker exec phylax-test ls -lah /var/lib/phylax/

# 8. Stop container
docker stop phylax-test
docker rm phylax-test
```

### Schritt 5: CI/CD Pipeline Checks

Wenn alle Tests grün sind ✅:

| Check | Status | Details |
|-------|--------|---------|
| ESLint | ✅ | No linting errors |
| Prettier | ✅ | Code formatting OK |
| Go gofmt | ✅ | Go formatting OK |
| Go vet | ✅ | No suspicious constructs |
| Go unit tests | ✅ | Build succeeds |
| Contract tests | ✅ | 37/38 pass, 1 skipped (Linux) |
| Docker build | ✅ | Multi-platform image built |

### Schritt 6: Image Inspection (nach GitHub build)

```bash
# List images in registry
docker pull ghcr.io/noschvie/phylax-syslog-service:feature-go-port-phase0

# Check image size
docker images ghcr.io/noschvie/phylax-syslog-service

# Inspect image details
docker inspect ghcr.io/noschvie/phylax-syslog-service:feature-go-port-phase0

# Check health
docker run --rm ghcr.io/noschvie/phylax-syslog-service:feature-go-port-phase0 version
```

---

## 🔍 Troubleshooting

### Problem: build-docker Job skipped
**Grund:** `test-go-service` hat gefailed  
**Lösung:** Prüfen Sie die `test-go-service` Logs auf Fehler

### Problem: Docker build timeout
**Grund:** ARM64 Emulation kann langsam sein  
**Lösung:** Reduzieren Sie auf single-platform (nur amd64) in docker-build.yml

### Problem: Health check failing
**Grund:** Service startet nicht oder Port nicht verfügbar  
**Lösung:** 
- Prüfen Sie die Environment-Variablen
- Erhöhen Sie den `--start-period` Wert
- Lesen Sie die Logs: `docker logs <container>`

---

## 📊 Expected Results

Nach erfolgreichem Workflow:

✅ **GitHub Actions Workflow**
- [ ] test-nodejs: PASSED
- [ ] test-go-service: PASSED
- [ ] build-docker: PASSED
- [ ] viewer: PASSED
- [ ] viewer-e2e: PASSED

✅ **Docker Image**
- Multi-platform (linux/amd64, linux/arm64)
- Base: distroless/static
- Runs as: UID/GID 1000

✅ **Service Health**
- `/health` returns 200 OK
- `/metrics` returns Prometheus text
- Syslog UDP receiver listening
- Database initialized (if enabled)

---

## 🚀 Next Steps

1. **Wait for GitHub Actions** to complete (5-10 minutes)
2. **Check workflow status** at https://github.com/Noschvie/phylax-syslog-service/actions
3. **Review Docker image** in Container Registry
4. **Merge to development** when ready
5. **Tag release** (v2026.12.01.X) for production

---

**Last Updated:** 2026-12-01  
**Workflow File:** `.github/workflows/test.yml`, `.github/workflows/docker-build.yml`  
**Docker File:** `service/Dockerfile`  
**Build Args:** VERSION
