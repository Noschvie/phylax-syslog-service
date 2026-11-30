// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

/**
 * All metrics of the service in one place. Exposed by GET /metrics.
 * Components increment counters directly; gauges that describe current state
 * get a collector from the component that owns the state.
 */
import { monitorEventLoopDelay } from 'perf_hooks';
import { MetricsRegistry } from './utils/metricsRegistry.js';
import { appVersion } from './utils/version.js';

export const registry = new MetricsRegistry();

const PREFIX = 'phylax_syslog_';

// --- Reception ---------------------------------------------------------------

export const messagesReceived = registry.counter({
  name: `${PREFIX}messages_received_total`,
  help: 'Syslog messages received, by detected format (rfc5424, rfc3164, phylax, fallback)',
  labelNames: ['format'],
  initialLabels: ['rfc5424', 'rfc3164', 'phylax', 'fallback'].map((format) => ({ format })),
});

export const bytesReceived = registry.counter({
  name: `${PREFIX}received_bytes_total`,
  help: 'Bytes of syslog datagrams received',
});

export const messageErrors = registry.counter({
  name: `${PREFIX}message_errors_total`,
  help: 'Messages that could not be processed because of an internal error',
});

export const socketErrors = registry.counter({
  name: `${PREFIX}socket_errors_total`,
  help: 'Errors reported by the UDP socket',
});

export const udpReceiveDrops = registry.counter({
  name: `${PREFIX}udp_receive_drops_total`,
  help: 'Datagrams dropped by the kernel because the socket receive buffer was full (Linux)',
});

export const udpReceiveQueueBytes = registry.gauge({
  name: `${PREFIX}udp_receive_queue_bytes`,
  help: 'Bytes waiting in the socket receive buffer (Linux)',
});

export const udpReceiveBufferBytes = registry.gauge({
  name: `${PREFIX}udp_receive_buffer_bytes`,
  help: 'Effective socket receive buffer size as reported by the kernel',
});

// --- Writing -----------------------------------------------------------------

export const linesWritten = registry.counter({
  name: `${PREFIX}lines_written_total`,
  help: 'Log lines written to disk',
});

export const writeErrors = registry.counter({
  name: `${PREFIX}write_errors_total`,
  help: 'Failed writes to a log file (lines are kept and retried)',
});

export const linesDropped = registry.counter({
  name: `${PREFIX}lines_dropped_total`,
  help: 'Lines dropped because the write buffer of a logger was full after repeated write errors',
});

export const writeDuration = registry.summary({
  name: `${PREFIX}write_duration_seconds`,
  help: 'Duration of appending buffered lines to a log file',
});

export const bufferedLines = registry.gauge({
  name: `${PREFIX}buffered_lines`,
  help: 'Lines received but not yet written to disk',
});

export const lastFlushTimestamp = registry.gauge({
  name: `${PREFIX}last_flush_timestamp_seconds`,
  help: 'Unix time of the last completed periodic flush',
});

// --- Loggers -----------------------------------------------------------------

export const loggersActive = registry.gauge({
  name: `${PREFIX}loggers_active`,
  help: 'Hosts with their own logger in memory',
});

export const loggersMax = registry.gauge({
  name: `${PREFIX}loggers_max`,
  help: 'Configured maximum number of loggers (SYSLOG_MAX_LOGGERS)',
});

export const loggersReleased = registry.counter({
  name: `${PREFIX}loggers_released_total`,
  help: 'Loggers released from memory after SYSLOG_LOGGER_IDLE_TIMEOUT',
});

export const overflowMessages = registry.counter({
  name: `${PREFIX}overflow_messages_total`,
  help: 'Messages written to _overflow.log because the logger limit was reached',
});

// --- Rotation, compression, retention ----------------------------------------

export const rotations = registry.counter({
  name: `${PREFIX}rotations_total`,
  help: 'Log file rotations, by reason (daily, size)',
  labelNames: ['reason'],
  initialLabels: [{ reason: 'daily' }, { reason: 'size' }],
});

export const compressions = registry.counter({
  name: `${PREFIX}compressions_total`,
  help: 'Compression jobs, by result (success, failure)',
  labelNames: ['result'],
  initialLabels: [{ result: 'success' }, { result: 'failure' }],
});

export const compressionDuration = registry.summary({
  name: `${PREFIX}compression_duration_seconds`,
  help: 'Duration of compressing a rotated file',
});

export const compressionQueueLength = registry.gauge({
  name: `${PREFIX}compression_queue_length`,
  help: 'Rotated files waiting for compression',
});

export const retentionRuns = registry.counter({
  name: `${PREFIX}retention_runs_total`,
  help: 'Retention cleanup runs, by result (success, failure)',
  labelNames: ['result'],
  initialLabels: [{ result: 'success' }, { result: 'failure' }],
});

export const retentionDeletedFiles = registry.counter({
  name: `${PREFIX}retention_deleted_files_total`,
  help: 'Rotated files and archives deleted by the retention cleanup',
});

// --- Database (SYSLOG_DB_ENABLED) -------------------------------------------

export const dbRowsWritten = registry.counter({
  name: `${PREFIX}db_rows_written_total`,
  help: 'Messages written to the database',
});

export const dbWriteErrors = registry.counter({
  name: `${PREFIX}db_write_errors_total`,
  help: 'Failed database batches (rows are kept and retried)',
});

export const dbRowsDropped = registry.counter({
  name: `${PREFIX}db_rows_dropped_total`,
  help: 'Messages dropped because the database buffer was full after repeated write errors',
});

export const dbRowsDeleted = registry.counter({
  name: `${PREFIX}db_rows_deleted_total`,
  help: 'Messages deleted from the database by the retention',
});

export const dbBatchDuration = registry.summary({
  name: `${PREFIX}db_batch_duration_seconds`,
  help: 'Duration of writing one batch to the database',
});

export const dbPendingRows = registry.gauge({
  name: `${PREFIX}db_pending_rows`,
  help: 'Messages waiting for the next database batch',
});

export const dbSizeBytes = registry.gauge({
  name: `${PREFIX}db_size_bytes`,
  help: 'Size of the database file including the WAL file',
});

// --- Process -----------------------------------------------------------------

registry.gauge({
  name: `${PREFIX}build_info`,
  help: 'Version of the running service (value is always 1)',
  labelNames: ['version', 'nodejs'],
  collect: () => [{ labels: { version: appVersion, nodejs: process.version }, value: 1 }],
});

const startTimeSeconds = Math.round(Date.now() / 1000 - process.uptime());
registry.gauge({
  name: 'process_start_time_seconds',
  help: 'Start time of the process since unix epoch in seconds',
  collect: () => startTimeSeconds,
});

registry.gauge({
  name: 'process_resident_memory_bytes',
  help: 'Resident memory size in bytes',
  collect: () => process.memoryUsage.rss(),
});

registry.gauge({
  name: 'nodejs_heap_used_bytes',
  help: 'Used V8 heap in bytes',
  collect: () => process.memoryUsage().heapUsed,
});

// Event loop delay: how long timers and I/O callbacks wait. High values mean
// the process is overloaded (e.g. on a busy Raspberry Pi).
const eventLoopDelay = monitorEventLoopDelay({ resolution: 20 });
eventLoopDelay.enable();
registry.gauge({
  name: 'nodejs_eventloop_delay_p99_seconds',
  help: '99th percentile of the event loop delay since the previous scrape',
  collect: () => {
    const value = eventLoopDelay.percentile(99) / 1e9;
    eventLoopDelay.reset();
    return value;
  },
});
