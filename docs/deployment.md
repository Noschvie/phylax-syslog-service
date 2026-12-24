# Deployment

## Docker Image

Images are built by GitHub Actions for `linux/amd64` and `linux/arm64` and published to the GitHub Container Registry:

```
ghcr.io/noschvie/phylax-syslog-service:<tag>
```

| Tag | Source | Use |
| --- | --- | --- |
| `latest` | newest release tag | Latest release |
| `<YYYY>.<MM>.<DD>[.<N>]` | release tag `vYYYY.MM.DD[.N]`, e.g. `2026.12.01.1` | Pinned release (recommended for production) |
| `main` | branch `main` | Current state, may contain unreleased changes |
| `sha-<commit>` | every push | Single build; cleaned up regularly by the `cleanup-ghcr` workflow |

Image details:

- A single static Go binary on `gcr.io/distroless/static-debian13:nonroot`: no shell, no package manager
- Runs as UID/GID 1000; the binary is read-only for it, only `/var/log/syslog` and `/var/lib/phylax` are writable
- The binary is PID 1 and handles `SIGTERM` itself, so the service shuts down cleanly
- The base image contains the time zone database for the `TZ` variable
- Exposes `514/udp` and `8091/tcp` (health and metrics, see [monitoring.md](monitoring.md)), log directory `/var/log/syslog`
- Built-in `HEALTHCHECK` (see [below](#health-check))
- The version is the image tag (e.g. `2026.12.01.1`), built into the binary and shown in `/health` and `/metrics`

## Docker Compose

The repository contains two Compose files:

| File | Use | Images | Defaults |
| --- | --- | --- | --- |
| `docker-compose.yml` | Operation | pre-built from GHCR, tag `IMAGE_TAG` | `LOG_FORMAT=json`, `LOG_LEVEL=info`, limits 2 CPUs / 512 MB |
| `docker-compose_dev.yml` | Work on the code | built from this checkout (`service/`, `viewer/`, `--build`) | `LOG_FORMAT=text`, `LOG_LEVEL=debug`, limits 1 CPU / 256 MB |

`IMAGE_TAG` in `.env` selects the version of **both** images, so service and viewer always match: `latest` (newest release, default), `main` (current state, unreleased), or a pinned release such as `2026.12.01.5` (recommended for production).

Both files:

- publish `514:514/udp`
- mount `./volumes/logs` to `/var/log/syslog`, `./volumes/service-log` to `/var/log/phylax-service` (service log file, `SERVICE_LOG_FILE`) and `./volumes/data` to `/var/lib/phylax` (message database, only used with `SYSLOG_DB_ENABLED=true`)
- name the services and containers `phylax-syslog` and `phylax-syslog-viewer`
- run the containers as `${USER_ID:-1000}:${GROUP_ID:-1000}`
- read `.env` if it exists
- restart with `unless-stopped`
- give the service 30 s to shut down (`stop_grace_period`)
- rotate the container's own log (`json-file`, size-limited)

### First start

```bash
cp .env.example .env              # then set TZ
mkdir -p volumes/logs volumes/service-log volumes/data
sudo chown 1000:1000 volumes/logs volumes/service-log volumes/data # or the USER_ID/GROUP_ID you use

docker compose up -d
docker compose logs -f
```

### Web GUI (Phylax Syslog Viewer)

Both Compose files contain the viewer as opt-in profile `viewer` (image `ghcr.io/noschvie/phylax-syslog-viewer`, same `IMAGE_TAG` as the service):

```bash
# .env
SYSLOG_DB_ENABLED=true
HEALTH_HOST=0.0.0.0     # service status card; the health port stays unpublished

docker compose --profile viewer up -d
# http://<host>:8090  (VIEWER_PORT)
```

The viewer mounts `./volumes/data`, runs as `${USER_ID}:${GROUP_ID}` like the service and opens the database read-only. With `OIDC_ISSUER_URL` set, users sign in with Keycloak and need the client role `syslog-viewer`; without it the viewer is open to everyone who reaches the port ("No sign-in" in the top bar). Keycloak setup and all variables: [../viewer/README.md](../viewer/README.md#sign-in-keycloak).

#### Below a path of an existing host

Example: the viewer at `https://server.example.com/syslog/`, the host `server.example.com` already exists in Nginx Proxy Manager (NPM) for another application.

1. `.env` on the Docker host:

   ```bash
   BASE_PATH=/syslog
   OIDC_CALLBACK_URL=https://server.example.com/syslog/auth/callback
   OIDC_COOKIE_SECURE=true
   ```

   `docker compose --profile viewer up -d --force-recreate phylax-syslog-viewer`. With a callback URL that does not end in `/syslog/auth/callback` the viewer does not start and names the expected ending in its log.

2. NPM → *Hosts* → *Proxy Hosts* → `server.example.com` → *Custom locations* → *Add location*:
   - *Define location*: `/syslog/`
   - *Scheme* `http`, *Forward Hostname / IP* the Docker host (e.g. `hadersdorf`), *Forward Port* `8090` (`VIEWER_PORT`)
   - Leave the forward hostname without a path: NPM then passes `/syslog/…` unchanged, which the viewer expects. A path such as `hadersdorf/` would strip the prefix and break all links.
   - Gear icon (advanced) of the location, for the live view:

     ```nginx
     proxy_buffering off;
     proxy_read_timeout 1h;
     ```

   The host keeps its SSL certificate and *Force SSL*; the session cookie is `Secure`.

   NPM's location `/syslog/` does not match `/syslog` without slash; open `https://server.example.com/syslog/`, or add the same in the host's *Advanced* tab: `location = /syslog { return 301 /syslog/; }`.

3. Keycloak client `phylax-syslog-viewer`:
   - Valid redirect URIs: `https://server.example.com/syslog/auth/callback`
   - Valid post logout redirect URIs: `https://server.example.com/syslog/`
   - Web origins: `https://server.example.com`

4. Check: `https://server.example.com/syslog/` shows the sign-in page, the browser's developer tools show only requests below `/syslog/`, and after sign-in the live view connects. The Docker health check keeps calling `/healthz` at the root inside the container; `https://server.example.com/syslog/healthz` works as well.

The session cookie is limited to `/syslog`, so several applications on the same host do not see each other's sessions.

### Update

```bash
docker compose pull
docker compose up -d                       # with the viewer: --profile viewer
```

With a pinned release, first set the new `IMAGE_TAG` in `.env`.

### UDP receive buffer

Syslog over UDP has no flow control: when messages arrive faster than the service processes them, they wait in the socket receive buffer, and when that is full, the kernel drops them silently. The service requests `SYSLOG_UDP_BUFFER_SIZE` (default 1 MiB).

Linux grants at most `net.core.rmem_max`. This is a host setting that also applies to containers and cannot be changed per container. On many systems, including Raspberry Pi OS, it is about 208 KB. The service then logs at startup:

```
UDP receive buffer limited by the kernel to 425984 bytes. Raise net.core.rmem_max on the host ...
```

Raise the limit on the Docker host:

```bash
sudo sysctl -w net.core.rmem_max=1048576
echo 'net.core.rmem_max=1048576' | sudo tee /etc/sysctl.d/90-phylax-syslog.conf   # permanent
docker compose restart
```

Whether messages are lost shows the metric `phylax_syslog_udp_receive_drops_total` (see [monitoring.md](monitoring.md#reception)). Measured with a burst of 5,000 messages sent without pause over loopback: 1,573 received with a buffer of 80 KB, 3,659 with 1 MiB. Real devices send far less at once; the buffer covers bursts such as many devices reconnecting after a power failure.

### Permissions and port 514

The image runs as UID/GID 1000, the Compose files as `${USER_ID:-1000}:${GROUP_ID:-1000}`. The log directory must be writable for that user:

- **Bind mount** (`./volumes/logs`, as in the Compose files): the host directory must belong to the UID/GID the container runs as, e.g. `sudo chown 1000:1000 volumes/logs`.
- **Named volume** (`-v syslog-logs:/var/log/syslog`): Docker initializes it from the image with owner 1000:1000. Works as long as the container runs as UID 1000; with a different `USER_ID` change the owner of the volume once.

Binding port 514 inside the container still works, because Docker allows unprivileged ports from 0 inside containers by default (`net.ipv4.ip_unprivileged_port_start=0`, Docker 20.10 and newer). If the service fails with `permission denied` on bind, the host's Docker version or a hardened runtime overrides this; publish a high container port instead, e.g. `514:5514/udp` with `SYSLOG_PORT=5514`.

If the log directory is not writable for the container user, the service stops at startup with `SYSLOG_LOG_DIR directory is not accessible`.

## Health Check

The image defines:

```dockerfile
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/phylax-syslog-service", "healthcheck"]
```

The image has no shell or `wget`, so the binary checks itself: `healthcheck` requests `http://127.0.0.1:${HEALTH_PORT}/health`, prints the report and exits with `0` for HTTP 200, otherwise `1`. The endpoint answers `503` only when a check fails: the UDP socket is not listening, the log directory is not writable, a log file cannot be written, or no flush completed for a while. Problems that do not stop the service (failed compression, logger limit reached) are reported as `degraded` with `200`. Details: [monitoring.md](monitoring.md#health). By default the endpoint listens on `127.0.0.1` inside the container and does not need to be published.

**Do not override the health check in a Compose file with a TCP check on port 514.** Syslog uses UDP, a TCP connection is always refused and the container stays `unhealthy`. If you need to set it in Compose, use the same command as the image:

```yaml
healthcheck:
  test: ["CMD", "/phylax-syslog-service", "healthcheck"]
  interval: 30s
  timeout: 5s
  retries: 3
  start_period: 10s
```

Check the state:

```bash
docker inspect --format '{{json .State.Health}}' phylax-syslog | jq '.Status, .Log[-1]'
```

## Configuring Senders

Point the syslog target of your devices to the Docker host, UDP port 514.

| Sender | Setting |
| --- | --- |
| Tasmota | `LogHost <docker-host>`, `LogPort 514`, `SysLog 2` (level) |
| rsyslog | `*.* @<docker-host>:514` (single `@` = UDP) |
| Docker containers | `--log-driver syslog --log-opt syslog-address=udp://<docker-host>:514` |

## Troubleshooting

| Symptom | Cause / check |
| --- | --- |
| Container `unhealthy` | `docker exec phylax-syslog /phylax-syslog-service healthcheck` shows which check fails (also in `docker inspect`, see above). Also: health check overridden with a TCP check (see above), or the service did not start (`docker compose logs`) |
| No files in `volumes/logs` | `SYSLOG_LOG_DIR` is not `/var/log/syslog`, so the files are written inside the container. The directory in use is logged at startup: `docker compose logs phylax-syslog \| grep "file writer started"` |
| Files named after an IP address (`172.22.0.1.log`) | Message format not recognized, the fallback uses the sender address as hostname. Check the raw line in the file. |
| No messages at all | Is the port published as UDP (`514:514/udp`)? Does the host firewall allow UDP 514? Test with `echo "<14>Nov 30 21:00:00 test app: hi" \| nc -u -w1 <host> 514` |
| Startup error `... must be a valid port` / `Expected boolean value` | Invalid value in `.env`, see [configuration.md](configuration.md) |
| Timestamps off by one or two hours | `TZ` missing or misspelled, see [configuration.md](configuration.md#time-zone) |
| `_overflow.log` appears | More hosts than `SYSLOG_MAX_LOGGERS` sent messages within `SYSLOG_LOGGER_IDLE_TIMEOUT`. Check the warning `Logger limit reached` in the service log: legitimate hosts → raise the limit; unknown hostnames → someone is sending spoofed messages to port 514. |
| Messages contain `#012` | Line breaks inside a message are written as `#012` so every message stays on one line, see [architecture.md](architecture.md#output-line-format). |
| Container restarts repeatedly | The service exits with code 1 after fatal errors (`docker inspect --format '{{.State.ExitCode}}' phylax-syslog`); `unless-stopped` restarts it. Look for `"level":60` lines in the log. |
| Disk filling up | Check `SYSLOG_LOG_RETENTION_DAYS` (logged at startup as `syslogLogRetentionDays`, `0` = keep forever) and the `LogRetention` lines in the service log. Lower the value or reduce `SYSLOG_FILE_SIZE_LIMIT`. |

Service logs with only warnings and errors:

```bash
docker logs phylax-syslog 2>&1 | jq -c 'select(.level >= 40)'
```
