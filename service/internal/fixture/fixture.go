// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package fixture creates the contract fixture database for the Phylax Syslog
// Viewer tests (see cmd/create-fixture-db).
package fixture

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/noschvie/phylax-syslog-service/internal/config"
	"github.com/noschvie/phylax-syslog-service/internal/database"
	"github.com/noschvie/phylax-syslog-service/internal/logging"
	"github.com/noschvie/phylax-syslog-service/internal/message"
)

// baseTime: 1 December 2026, 10:00 UTC; messages are one minute apart.
var baseTime = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// Message is one fixture datagram.
type Message struct {
	Minutes int // after baseTime
	Sender  string
	Raw     string
}

// Messages are the fixture datagrams.
var Messages = []Message{
	{0, "192.168.1.21", `<134>1 2026-12-01T11:00:00.250+01:00 tasmota-9FBF00 tasmota - - - MQT: tele/tasmota_9FBF00/STATE = {"POWER":"ON"}`},
	{1, "192.168.1.21", `<134>1 2026-12-01T11:01:00.000+01:00 tasmota-9FBF00 tasmota - - - WIF: link down`},
	{2, "192.168.1.22", `<131>1 2026-12-01T10:02:00Z tasmota-A1B2C3 tasmota - - - APP: Restart reason: exception`},
	{3, "192.168.1.5", `<165>1 2026-12-01T10:03:00.003Z router evntslog - ID47 [exampleSDID@32473 iut="3" eventSource="Application"] An application event log entry`},
	{4, "192.168.1.5", `<0>Dec  1 11:04:00 router kernel: Kernel panic - not syncing`},
	{5, "192.168.1.10", `<12>Dec  1 11:05:00 nas smartd[812]: Device: /dev/sda, SMART Prefailure Attribute changed`},
	{6, "192.168.1.10", `<30>Dec  1 11:06:00 nas systemd[1]: Started Daily backup.`},
	{7, "192.168.1.10", "<14>2026-12-01 11:07:00,123 nas backup: Backup finished\nfiles: 1234\nsize: 5 GB"},
	{8, "192.168.1.30", `plain text without syslog header`},
	{9, "192.168.1.31", `<15>Dec  1 11:09:00 kitchen-display app: Grüße aus der Küche – ✓`},
	{10, "192.168.1.5", `<11>Dec  1 11:10:00 router dnsmasq[455]: failed to access /etc/hosts: Permission denied`},
	{11, "192.168.1.21", `<135>1 2026-12-01T11:11:00+01:00 tasmota-9FBF00 tasmota - - - DBG: free heap 21544`},
	// Previous day, for time-range filters
	{-1440, "192.168.1.10", `<14>Nov 30 11:00:00 nas cron: daily job started`},
	{-1439, "192.168.1.5", `<13>Nov 30 11:01:00 router ntpd: time synchronized`},
}

// Summary describes the fixture; the viewer tests rely on it.
var Summary = struct {
	Messages int
	Hosts    int // tasmota-9FBF00, tasmota-A1B2C3, router, nas, kitchen-display, 192.168.1.30 (fallback)
	Formats  map[string]int
}{
	Messages: 14,
	Hosts:    6,
	Formats:  map[string]int{"rfc5424": 5, "rfc3164": 7, "phylax": 1, "fallback": 1},
}

// Create writes the fixture database to path, replacing an existing one.
// RFC 3164 and Phylax timestamps carry no zone and are read as local time:
// UTC is used while writing, so the fixture is the same on every machine.
func Create(path string) error {
	previous := time.Local
	time.Local = time.UTC
	defer func() { time.Local = previous }()

	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	writer := database.New(&config.Config{
		SyslogDBEnabled:       true,
		SyslogDBPath:          path,
		SyslogDBFlushInterval: 3600000, // written by Stop
		SyslogDBRetentionDays: 0,       // keep the fixed, old times
	}, &logging.Logger{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err := writer.Start(); err != nil {
		return err
	}

	// Insert in reception order, so ids follow time
	ordered := append([]Message(nil), Messages...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Minutes < ordered[j].Minutes })
	for _, m := range ordered {
		reception := baseTime.Add(time.Duration(m.Minutes) * time.Minute)
		writer.Add(message.Parse(m.Raw, reception, m.Sender))
	}
	// Writes the rest and checkpoints the WAL into the file
	return writer.Stop()
}
