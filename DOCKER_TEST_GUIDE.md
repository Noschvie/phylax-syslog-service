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
- Output: `phylax-syslog-service:latest`
- Multi-Platform: `linux/amd64,linux/arm64` (via QEMU)
- Build Args:
  - `VERSION`: GitHub ref + SHA
  - `COMMIT`: Full commit SHA
  - `BUILD_TIME`: ISO 8601 timestamp

### Schritt 3: Image Details

**Base Image:** `gcr.io/distroless/base-debian13:nonroot`
- Minimal (security hardened)
- Kein Shell, kein Package Manager
- 12 MB base image

**Build Stage:** `golang:1.27.1-alpine`
- CGO_ENABLED=0 (maximum portability)
- Strip debug symbols (-s -w)
- Optimize for size

**Exposed Ports:**
- 514/udp - Syslog receiver
- 8091/tcp - Health/Metrics API

**Health Check:**
```bash
wget -q -T 3 -O /dev/null http://127.0.0.1:8091/health
# Interval: 30s, Timeout: 5s, Retries: 3
```

### Schritt 4: Lokales Testing (wenn Docker vorhanden)

```bash
# 1. Build the Docker image
docker build -t phylax-syslog-service:dev \
  --build-arg VERSION=dev \
  --build-arg COMMIT=$(git rev-parse HEAD) \
  --build-arg BUILD_TIME=$(date -u +'%Y-%m-%dT%H:%M:%SZ') \
  -f service/Dockerfile \
  ./service

# 2. Run the container
docker run -d \
  --name phylax-test \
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
| Contract tests | ✅ | 34/38 pass (4 expected Windows fails) |
| Docker build | ✅ | Multi-platform image built |

### Schritt 6: Image Inspection (nach GitHub build)

```bash
# List images in registry
docker pull ghcr.io/Noschvie/phylax-syslog-service:feature-go-port-phase0

# Check image size
docker images ghcr.io/Noschvie/phylax-syslog-service

# Inspect image details
docker inspect ghcr.io/Noschvie/phylax-syslog-service:feature-go-port-phase0

# Check health
docker run --rm ghcr.io/Noschvie/phylax-syslog-service:feature-go-port-phase0 --version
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
- Size: ~50-70 MB
- Base: distroless
- Runs as: nonroot (UID 65532)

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

**Last Updated:** 2026-12-01 12:52  
**Workflow File:** `.github/workflows/test.yml`, `.github/workflows/docker-build.yml`  
**Docker File:** `service/Dockerfile`  
**Build Args:** VERSION, COMMIT, BUILD_TIME
