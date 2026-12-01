// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package receiver

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// procNetUDP lists every UDP socket of the network namespace, i.e. of the
// container (Linux only). Columns used (whitespace separated):
//
//	1 local_address      "0100007F:0202" (IPv4 hex : port hex)
//	4 tx_queue:rx_queue  bytes queued, hex
//	12 drops             datagrams dropped because the receive buffer was full
const procNetUDP = "/proc/net/udp"

// UDPSocketStats are the kernel statistics of the receive socket.
type UDPSocketStats struct {
	Drops       uint64
	QueuedBytes uint64
}

// ParseProcNetUDP sums the statistics of all sockets bound to port. ok is
// false if no socket matches.
func ParseProcNetUDP(text string, port int) (stats UDPSocketStats, ok bool) {
	suffix := fmt.Sprintf(":%04X", port)
	lines := strings.Split(text, "\n")
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 13 {
			continue
		}
		if !strings.HasSuffix(strings.ToUpper(fields[1]), suffix) {
			continue
		}
		ok = true
		if drops, err := strconv.ParseUint(fields[12], 10, 64); err == nil {
			stats.Drops += drops
		}
		if _, rx, found := strings.Cut(fields[4], ":"); found {
			if queued, err := strconv.ParseUint(rx, 16, 64); err == nil {
				stats.QueuedBytes += queued
			}
		}
	}
	return stats, ok
}

// ReadUDPSocketStats reads the statistics of the socket on port; ok is false
// if they are not available (not Linux, no such socket).
func ReadUDPSocketStats(port int) (UDPSocketStats, bool) {
	data, err := os.ReadFile(procNetUDP)
	if err != nil {
		return UDPSocketStats{}, false
	}
	return ParseProcNetUDP(string(data), port)
}
