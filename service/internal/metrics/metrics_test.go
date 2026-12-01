// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package metrics

import (
	"testing"

	dto "github.com/prometheus/client_model/go"
)

func TestRegistryHasEveryMetric(t *testing.T) {
	zero := func() float64 { return 0 }
	RegisterState(State{
		UDPStats:         func() (float64, float64, bool) { return 0, 0, false },
		UDPReceiveBuffer: zero, BufferedLines: zero, LastFlushUnix: zero,
		LoggersActive: zero, LoggersMax: zero, CompressionQueue: zero,
		DBPendingRows: zero, DBSizeBytes: zero, Version: "test",
	})

	families, err := Registry.Gather()
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]dto.MetricType{}
	for _, f := range families {
		types[f.GetName()] = f.GetType()
	}

	want := map[string]dto.MetricType{
		"messages_received_total": dto.MetricType_COUNTER, "received_bytes_total": dto.MetricType_COUNTER,
		"message_errors_total": dto.MetricType_COUNTER, "socket_errors_total": dto.MetricType_COUNTER,
		"udp_receive_queue_bytes": dto.MetricType_GAUGE, "udp_receive_buffer_bytes": dto.MetricType_GAUGE,
		"lines_written_total": dto.MetricType_COUNTER, "write_errors_total": dto.MetricType_COUNTER,
		"lines_dropped_total": dto.MetricType_COUNTER, "write_duration_seconds": dto.MetricType_SUMMARY,
		"buffered_lines": dto.MetricType_GAUGE, "last_flush_timestamp_seconds": dto.MetricType_GAUGE,
		"loggers_active": dto.MetricType_GAUGE, "loggers_max": dto.MetricType_GAUGE,
		"loggers_released_total": dto.MetricType_COUNTER, "overflow_messages_total": dto.MetricType_COUNTER,
		"rotations_total": dto.MetricType_COUNTER, "compressions_total": dto.MetricType_COUNTER,
		"compression_duration_seconds": dto.MetricType_SUMMARY, "compression_queue_length": dto.MetricType_GAUGE,
		"retention_runs_total": dto.MetricType_COUNTER, "retention_deleted_files_total": dto.MetricType_COUNTER,
		"db_rows_written_total": dto.MetricType_COUNTER, "db_write_errors_total": dto.MetricType_COUNTER,
		"db_rows_dropped_total": dto.MetricType_COUNTER, "db_rows_deleted_total": dto.MetricType_COUNTER,
		"db_batch_duration_seconds": dto.MetricType_SUMMARY, "db_pending_rows": dto.MetricType_GAUGE,
		"db_size_bytes": dto.MetricType_GAUGE, "build_info": dto.MetricType_GAUGE,
	}
	for name, typ := range want {
		got, ok := types[prefix+name]
		if !ok {
			t.Errorf("%s%s missing", prefix, name)
		} else if got != typ {
			t.Errorf("%s%s has type %v, want %v", prefix, name, got, typ)
		}
	}
	// Without kernel statistics the drops counter has no sample (like null in Node.js)
	if _, ok := types[prefix+"udp_receive_drops_total"]; ok {
		t.Error("udp_receive_drops_total must be omitted when the statistics are unavailable")
	}
	for _, name := range []string{"go_goroutines", "go_memstats_heap_inuse_bytes"} {
		if _, ok := types[name]; !ok {
			t.Errorf("%s missing", name)
		}
	}
}
