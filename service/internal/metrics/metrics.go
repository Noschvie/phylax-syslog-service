// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package metrics holds all metrics of the service in one place (port of
// src/metrics.js). Exposed by GET /metrics.
//
// Components increment counters directly; gauges that describe current state
// are registered with RegisterState by the code that owns the state.
// Names, label names and types match the Node.js implementation.
package metrics

import (
	"runtime"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

const prefix = "phylax_syslog_"

// Registry holds every metric of the service.
var Registry = prometheus.NewRegistry()

func counter(name, help string) prometheus.Counter {
	c := prometheus.NewCounter(prometheus.CounterOpts{Name: prefix + name, Help: help})
	Registry.MustRegister(c)
	return c
}

func counterVec(name, help, label string, values ...string) *prometheus.CounterVec {
	c := prometheus.NewCounterVec(prometheus.CounterOpts{Name: prefix + name, Help: help}, []string{label})
	// Every known label value is exported from the start, at 0
	for _, value := range values {
		c.WithLabelValues(value)
	}
	Registry.MustRegister(c)
	return c
}

// summary has no quantiles, only _sum and _count (like the Node.js registry).
func summary(name, help string) prometheus.Summary {
	s := prometheus.NewSummary(prometheus.SummaryOpts{Name: prefix + name, Help: help})
	Registry.MustRegister(s)
	return s
}

// --- Reception ---------------------------------------------------------------

var (
	MessagesReceived = counterVec("messages_received_total",
		"Syslog messages received, by detected format (rfc5424, rfc3164, phylax, fallback)",
		"format", "rfc5424", "rfc3164", "phylax", "fallback")
	BytesReceived = counter("received_bytes_total", "Bytes of syslog datagrams received")
	MessageErrors = counter("message_errors_total",
		"Messages that could not be processed because of an internal error")
	SocketErrors = counter("socket_errors_total", "Errors reported by the UDP socket")
)

// --- Writing -----------------------------------------------------------------

var (
	LinesWritten = counter("lines_written_total", "Log lines written to disk")
	WriteErrors  = counter("write_errors_total", "Failed writes to a log file (lines are kept and retried)")
	LinesDropped = counter("lines_dropped_total",
		"Lines dropped because the write buffer of a logger was full after repeated write errors")
	WriteDuration = summary("write_duration_seconds", "Duration of appending buffered lines to a log file")
)

// --- Loggers -----------------------------------------------------------------

var (
	LoggersReleased = counter("loggers_released_total",
		"Loggers released from memory after SYSLOG_LOGGER_IDLE_TIMEOUT")
	OverflowMessages = counter("overflow_messages_total",
		"Messages written to _overflow.log because the logger limit was reached")
)

// --- Rotation, compression, retention ----------------------------------------

var (
	Rotations = counterVec("rotations_total", "Log file rotations, by reason (daily, size)",
		"reason", "daily", "size")
	Compressions = counterVec("compressions_total", "Compression jobs, by result (success, failure)",
		"result", "success", "failure")
	CompressionDuration = summary("compression_duration_seconds", "Duration of compressing a rotated file")
	RetentionRuns       = counterVec("retention_runs_total", "Retention cleanup runs, by result (success, failure)",
		"result", "success", "failure")
	RetentionDeletedFiles = counter("retention_deleted_files_total",
		"Rotated files and archives deleted by the retention cleanup")
)

// --- Database (SYSLOG_DB_ENABLED) -------------------------------------------

var (
	DBRowsWritten = counter("db_rows_written_total", "Messages written to the database")
	DBWriteErrors = counter("db_write_errors_total", "Failed database batches (rows are kept and retried)")
	DBRowsDropped = counter("db_rows_dropped_total",
		"Messages dropped because the database buffer was full after repeated write errors")
	DBRowsDeleted   = counter("db_rows_deleted_total", "Messages deleted from the database by retention or host deletion")
	DBBatchDuration = summary("db_batch_duration_seconds", "Duration of writing one batch to the database")
)

// State are the functions that report the current state on every scrape.
// Each must be safe for concurrent use.
type State struct {
	// UDP socket (Linux); ok=false omits the sample like null in Node.js
	UDPStats         func() (drops, queuedBytes float64, ok bool)
	UDPReceiveBuffer func() float64
	BufferedLines    func() float64
	LastFlushUnix    func() float64 // 0 before the first flush
	LoggersActive    func() float64
	LoggersMax       func() float64
	CompressionQueue func() float64
	DBPendingRows    func() float64
	DBSizeBytes      func() float64
	Version          string
}

// RegisterState registers the gauges for the current state, build info and
// the standard process and Go runtime metrics. Call once at startup.
func RegisterState(s State) {
	gauge := func(name, help string, f func() float64) {
		Registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: prefix + name, Help: help}, f))
	}

	Registry.MustRegister(udpCollector{stats: s.UDPStats})
	gauge("udp_receive_buffer_bytes", "Effective socket receive buffer size as reported by the kernel", s.UDPReceiveBuffer)
	gauge("buffered_lines", "Lines received but not yet written to disk", s.BufferedLines)
	gauge("last_flush_timestamp_seconds", "Unix time of the last completed periodic flush", s.LastFlushUnix)
	gauge("loggers_active", "Hosts with their own logger in memory", s.LoggersActive)
	gauge("loggers_max", "Configured maximum number of loggers (SYSLOG_MAX_LOGGERS)", s.LoggersMax)
	gauge("compression_queue_length", "Rotated files waiting for compression", s.CompressionQueue)
	gauge("db_pending_rows", "Messages waiting for the next database batch", s.DBPendingRows)
	gauge("db_size_bytes", "Size of the database file including the WAL file", s.DBSizeBytes)

	buildInfo := prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: prefix + "build_info",
		Help: "Version of the running service (value is always 1)",
	}, []string{"version", "go"})
	buildInfo.WithLabelValues(s.Version, runtime.Version()).Set(1)
	Registry.MustRegister(buildInfo)

	// process_start_time_seconds, process_resident_memory_bytes, ... (Linux)
	// and go_* runtime metrics such as go_goroutines and go_memstats_*
	Registry.MustRegister(
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		collectors.NewGoCollector(),
	)
}

// udpCollector exports the kernel statistics of the UDP socket. When they
// are not available (not Linux, socket not open), drops has no sample and
// the queue reports 0, as in the Node.js implementation.
type udpCollector struct {
	stats func() (drops, queuedBytes float64, ok bool)
}

var (
	udpDropsDesc = prometheus.NewDesc(prefix+"udp_receive_drops_total",
		"Datagrams dropped by the kernel because the socket receive buffer was full (Linux)", nil, nil)
	udpQueueDesc = prometheus.NewDesc(prefix+"udp_receive_queue_bytes",
		"Bytes waiting in the socket receive buffer (Linux)", nil, nil)
)

func (c udpCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- udpDropsDesc
	ch <- udpQueueDesc
}

func (c udpCollector) Collect(ch chan<- prometheus.Metric) {
	drops, queued, ok := c.stats()
	if ok {
		ch <- prometheus.MustNewConstMetric(udpDropsDesc, prometheus.CounterValue, drops)
	} else {
		queued = 0
	}
	ch <- prometheus.MustNewConstMetric(udpQueueDesc, prometheus.GaugeValue, queued)
}
