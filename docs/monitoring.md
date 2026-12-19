# Monitoring

The service provides an HTTP endpoint for health checks and metrics:

| Request | Content | Used by |
| --- | --- | --- |
| `GET /health` | JSON health report | Docker health check, Uptime Kuma, curl |
| `GET /metrics` | Metrics in Prometheus text format | Prometheus, VictoriaMetrics, Grafana Agent/Alloy, Telegraf |
| `GET /api/settings` | Effective retention settings | Viewer |

These also answer `HEAD`. The service additionally exposes token-protected host
deletion endpoints; see [the service README](../service/README.md#deleting-a-host).
Other paths answer `404`, other methods `405`.

## Address

| Variable | Default | Description |
| --- | --- | --- |
| `HEALTH_HOST` | `127.0.0.1` | Bind address. `127.0.0.1`: only inside the container. `0.0.0.0`: reachable from outside the container. |
| `HEALTH_PORT` | `8091` | TCP port |

The Docker health check always queries `127.0.0.1:${HEALTH_PORT}`, so use `127.0.0.1` or `0.0.0.0`.

To scrape the metrics from the host or another container, set `HEALTH_HOST=0.0.0.0` in `.env` and publish the port in the Compose file:

```yaml
ports:
  - "514:514/udp"
  - "127.0.0.1:8091:8091"   # host loopback only; use "8091:8091" for the whole network
```

The endpoint has no authentication. It contains no message contents (`/health` can name a host whose log file cannot be written), but publish it only on networks you trust.

## Health

```bash
curl -s http://127.0.0.1:8091/health
```

```json
{
  "status": "ok",
  "version": "2026.12.01.1",
  "uptimeSeconds": 86400,
  "checks": {
    "udp": { "status": "ok", "message": "Listening on UDP port 514" },
    "storage": { "status": "ok", "message": "Log directory /var/log/syslog is writable" },
    "flush": { "status": "ok", "message": "Last flush 2 s ago" },
    "compression": { "status": "ok", "message": "0 files waiting for compression" },
    "retention": { "status": "ok", "message": "Last cleanup 2026-12-01T23:30:00.012Z" },
    "loggers": { "status": "ok", "message": "42/1000 loggers active" },
    "database": { "status": "ok", "message": "312.4 MB, 0 messages pending" }
  }
}
```

Every check is `ok`, `degraded` or `fail`. The overall `status` is the worst of them.

| Check | `fail` | `degraded` |
| --- | --- | --- |
| `udp` | UDP socket not listening | – |
| `storage` | Log directory not writable, or the last write of a log file failed (e.g. disk full) | – |
| `flush` | No completed flush for 3 × `SYSLOG_FLUSH_INTERVAL` + 10 s (timer stopped or storage hanging) | – |
| `compression` | – | Last compression failed (until the next success), or more than 50 files waiting |
| `retention` | – | Last cleanup run failed |
| `loggers` | – | `SYSLOG_MAX_LOGGERS` reached within the last hour (messages go to `_overflow.log`) |
| `database` | Database not open, or the last batch failed (`ok` with "Disabled" when `SYSLOG_DB_ENABLED=false`) | Last database retention run failed |

| Overall status | HTTP status | Docker |
| --- | --- | --- |
| `ok` | 200 | healthy |
| `degraded` | 200 | healthy – the service works, but something needs attention |
| `fail` | 503 | unhealthy after 3 failed checks |

While the service is starting, `/health` answers `503` with the check `startup`.

### Uptime Kuma

Monitor type **HTTP(s) – Json Query**:

- URL: `http://<host>:8091/health`
- Json Query: `status`
- Expected Value: `ok`

This alerts on `degraded` as well. For alerts on `fail` only, use the monitor type **HTTP(s)**: it checks the status code and `503` counts as down.

## Metrics

```bash
curl -s http://127.0.0.1:8091/metrics
```

All service metrics start with `phylax_syslog_`. Counters start at 0 and are reset by a restart (Prometheus' `rate()` and `increase()` handle that).

### Reception

| Metric | Type | Description |
| --- | --- | --- |
| `phylax_syslog_messages_received_total{format}` | counter | Messages by detected format: `rfc5424`, `rfc3164`, `phylax`, `fallback` |
| `phylax_syslog_received_bytes_total` | counter | Bytes received |
| `phylax_syslog_message_errors_total` | counter | Messages that could not be processed (internal error) |
| `phylax_syslog_socket_errors_total` | counter | Errors of the UDP socket |
| `phylax_syslog_udp_receive_drops_total` | counter | Datagrams dropped by the kernel because the receive buffer was full (Linux, read from `/proc/net/udp`) |
| `phylax_syslog_udp_receive_queue_bytes` | gauge | Bytes waiting in the receive buffer (Linux) |
| `phylax_syslog_udp_receive_buffer_bytes` | gauge | Effective receive buffer as reported by the kernel (Linux reports twice the granted value) |

### Writing

| Metric | Type | Description |
| --- | --- | --- |
| `phylax_syslog_lines_written_total` | counter | Lines written to disk |
| `phylax_syslog_write_errors_total` | counter | Failed writes (lines are kept and retried) |
| `phylax_syslog_lines_dropped_total` | counter | Lines dropped after repeated write errors (buffer full) |
| `phylax_syslog_write_duration_seconds` | summary | Duration of a write (`_sum`, `_count`) |
| `phylax_syslog_buffered_lines` | gauge | Lines received but not yet written |
| `phylax_syslog_last_flush_timestamp_seconds` | gauge | Unix time of the last completed flush |

### Loggers

| Metric | Type | Description |
| --- | --- | --- |
| `phylax_syslog_loggers_active` | gauge | Hosts with their own logger in memory |
| `phylax_syslog_loggers_max` | gauge | `SYSLOG_MAX_LOGGERS` |
| `phylax_syslog_loggers_released_total` | counter | Loggers released after `SYSLOG_LOGGER_IDLE_TIMEOUT` |
| `phylax_syslog_overflow_messages_total` | counter | Messages written to `_overflow.log` |

### Rotation, compression, retention

| Metric | Type | Description |
| --- | --- | --- |
| `phylax_syslog_rotations_total{reason}` | counter | Rotations by reason: `daily`, `size` |
| `phylax_syslog_compressions_total{result}` | counter | Compressions: `success`, `failure` |
| `phylax_syslog_compression_duration_seconds` | summary | Duration of a compression |
| `phylax_syslog_compression_queue_length` | gauge | Files waiting for compression |
| `phylax_syslog_retention_runs_total{result}` | counter | Retention runs: `success`, `failure` |
| `phylax_syslog_retention_deleted_files_total` | counter | Files deleted by the retention |

### Database

Only when `SYSLOG_DB_ENABLED=true` (otherwise they stay at 0).

| Metric | Type | Description |
| --- | --- | --- |
| `phylax_syslog_db_rows_written_total` | counter | Messages written to the database |
| `phylax_syslog_db_write_errors_total` | counter | Failed batches (rows are kept and retried) |
| `phylax_syslog_db_rows_dropped_total` | counter | Messages dropped after repeated write errors (buffer full) |
| `phylax_syslog_db_rows_deleted_total` | counter | Messages deleted by retention or host deletion, including committed batches of failed jobs |
| `phylax_syslog_db_batch_duration_seconds` | summary | Duration of one batch |
| `phylax_syslog_db_pending_rows` | gauge | Messages waiting for the next batch |
| `phylax_syslog_db_size_bytes` | gauge | Database file including the WAL file |

### Process

| Metric | Type | Description |
| --- | --- | --- |
| `phylax_syslog_build_info{version,go}` | gauge | Always 1; version of the image (e.g. `2026.12.01.1`) and Go |
| `process_start_time_seconds` | gauge | Start time of the process |
| `process_resident_memory_bytes` | gauge | Resident memory |
| `process_cpu_seconds_total`, `process_open_fds`, ... | | Further standard process metrics of the Prometheus Go client (Linux) |
| `go_goroutines`, `go_memstats_heap_inuse_bytes`, ... | | Go runtime metrics of the Prometheus Go client |

Releases up to `2026.12.01.7` were the Node.js implementation, which exported `phylax_syslog_build_info{version,nodejs}`, `nodejs_heap_used_bytes` and `nodejs_eventloop_delay_p99_seconds` instead of the Go metrics. Dashboards and alerts that use them need an update (see the changelog).

## Prometheus

```yaml
scrape_configs:
  - job_name: phylax-syslog
    scrape_interval: 30s
    static_configs:
      - targets: ['docker-host:8091']
```

Useful queries:

```promql
# Messages per second, by format
sum by (format) (rate(phylax_syslog_messages_received_total[5m]))

# Share of messages that were not recognized (raw fallback)
rate(phylax_syslog_messages_received_total{format="fallback"}[1h])
  / ignoring(format) sum without(format) (rate(phylax_syslog_messages_received_total[1h]))

# Average write and compression duration
rate(phylax_syslog_write_duration_seconds_sum[5m]) / rate(phylax_syslog_write_duration_seconds_count[5m])
rate(phylax_syslog_compression_duration_seconds_sum[1d]) / rate(phylax_syslog_compression_duration_seconds_count[1d])
```

Example alerts:

```yaml
groups:
  - name: phylax-syslog
    rules:
      - alert: PhylaxSyslogUdpDrops
        expr: increase(phylax_syslog_udp_receive_drops_total[10m]) > 0
        labels: { severity: warning }
        annotations: { summary: 'Syslog messages dropped by the kernel (receive buffer full)' }

      - alert: PhylaxSyslogWriteErrors
        expr: increase(phylax_syslog_write_errors_total[10m]) > 0
        labels: { severity: critical }
        annotations: { summary: 'Syslog messages cannot be written to disk' }

      - alert: PhylaxSyslogFlushStalled
        expr: time() - phylax_syslog_last_flush_timestamp_seconds > 120
        labels: { severity: critical }
        annotations: { summary: 'No flush for more than 2 minutes' }

      - alert: PhylaxSyslogNoMessages
        expr: sum(rate(phylax_syslog_messages_received_total[30m])) == 0
        for: 30m
        labels: { severity: warning }
        annotations: { summary: 'No syslog messages received for 30 minutes' }

      - alert: PhylaxSyslogLoggerLimit
        expr: increase(phylax_syslog_overflow_messages_total[1h]) > 0
        labels: { severity: warning }
        annotations: { summary: 'Logger limit reached, messages go to _overflow.log' }

      - alert: PhylaxSyslogDatabaseWriteErrors
        expr: increase(phylax_syslog_db_write_errors_total[10m]) > 0
        labels: { severity: critical }
        annotations: { summary: 'Messages cannot be written to the database' }

      - alert: PhylaxSyslogCompressionFailed
        expr: increase(phylax_syslog_compressions_total{result="failure"}[1d]) > 0
        labels: { severity: warning }
        annotations: { summary: 'Compression of rotated log files failed' }
```

Adjust `PhylaxSyslogNoMessages` to how often your devices log.
