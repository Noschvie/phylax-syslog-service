// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package devices

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

func newDirectory() (*Directory, *bytes.Buffer) {
	var log bytes.Buffer
	return NewDirectory(slog.New(slog.NewTextHandler(&log, nil))), &log
}

func announce(d *Directory, mac, hostname, name, ip string) {
	d.HandleDiscovery("tasmota/discovery/"+mac+"/config",
		fmt.Appendf(nil, `{"ip":%q,"dn":%q,"fn":["Relay",null],"hn":%q,"mac":%q,"sw":"16.0.0","ft":"%%prefix%%/%%topic%%/","ver":1}`, ip, name, hostname, mac))
}

func wantName(t *testing.T, d *Directory, hostname, sender, want string) {
	t.Helper()
	device, ok := d.Lookup(hostname, sender)
	if ok != (want != "") || device.DeviceName != want {
		t.Errorf("Lookup(%q, %q) = %q, %v; want %q", hostname, sender, device.DeviceName, ok, want)
	}
}

func TestLookup(t *testing.T) {
	d, _ := newDirectory()
	announce(d, "AABBCC9FBF00", "tasmota-9FBF00-7936", " Top 24 Raumklima, SCD41 ", "192.168.1.94")
	announce(d, "AABBCC29CA50", "tasmota-29CA50-2640-eth", "Tasmota S3 ETH am Zaun", "192.168.7.233")
	announce(d, "AABBCC000001", "tasmota-000001", "Without address", "0.0.0.0")
	if d.Len() != 3 {
		t.Fatalf("Len = %d, want 3", d.Len())
	}
	tests := []struct {
		name, hostname, sender, want string
	}{
		{"hostname", "tasmota-9FBF00-7936", "10.9.9.9", "Top 24 Raumklima, SCD41"},
		{"hostname wins over address", "tasmota-9FBF00-7936", "192.168.7.233", "Top 24 Raumklima, SCD41"},
		{"hostname case-insensitive", "TASMOTA-9fbf00-7936", "", "Top 24 Raumklima, SCD41"},
		{"sender address", "unknown", "192.168.7.233", "Tasmota S3 ETH am Zaun"},
		{"sender address with port", "unknown", "192.168.1.94:514", "Top 24 Raumklima, SCD41"},
		{"fallback hostname is the address", "192.168.1.94", "", "Top 24 Raumklima, SCD41"},
		{"without address", "tasmota-000001", "", "Without address"},
		{"unspecified address is ignored", "unknown", "0.0.0.0", ""},
		{"unknown", "router", "192.168.1.5", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { wantName(t, d, tt.hostname, tt.sender, tt.want) })
	}
	if device, _ := d.Lookup("tasmota-9FBF00-7936", ""); device.Firmware != "16.0.0" || device.IPAddress != "192.168.1.94" {
		t.Errorf("firmware or address not read: %+v", device)
	}
}

func TestNilDirectory(t *testing.T) {
	var d *Directory
	wantName(t, d, "tasmota-9FBF00-7936", "192.168.1.94", "")
	if d.Len() != 0 {
		t.Error("nil directory is not empty")
	}
}

func TestChangedAndRemovedDevice(t *testing.T) {
	d, log := newDirectory()
	announce(d, "A1", "host-a", "Old name", "10.0.0.5")
	announce(d, "A1", "host-a", "New name", "10.0.0.6")
	wantName(t, d, "host-a", "", "New name")
	wantName(t, d, "x", "10.0.0.6", "New name")
	wantName(t, d, "x", "10.0.0.5", "")

	announce(d, "A1", "host-b", "New name", "10.0.0.6")
	wantName(t, d, "host-a", "", "")
	wantName(t, d, "host-b", "", "New name")

	// The same message again, as after a reconnect, is not logged again.
	before := log.Len()
	announce(d, "A1", "host-b", "New name", "10.0.0.6")
	if log.Len() != before {
		t.Errorf("unchanged device logged: %s", log.String()[before:])
	}

	d.HandleDiscovery("tasmota/discovery/A1/config", nil)
	wantName(t, d, "host-b", "10.0.0.6", "")
	if d.Len() != 0 {
		t.Errorf("Len = %d after removal", d.Len())
	}
	d.HandleDiscovery("tasmota/discovery/A1/config", nil) // unknown: no effect
}

func TestInvalidMessagesAreSkipped(t *testing.T) {
	d, log := newDirectory()
	announce(d, "A1", "host-a", "A", "10.0.0.5")
	for payload, want := range map[string]string{
		`{`:                      "invalid Tasmota discovery message",
		`{"hn":5}`:               "invalid Tasmota discovery message",
		`{"dn":"x"}`:             "without hostname",
		`{"dn":"x", "hn":"   "}`: "without hostname",
	} {
		log.Reset()
		d.HandleDiscovery("tasmota/discovery/A1/config", []byte(payload))
		if !strings.Contains(log.String(), want) || !strings.Contains(log.String(), "level=WARN") {
			t.Errorf("%s: log %q, want %q", payload, log, want)
		}
	}
	wantName(t, d, "host-a", "10.0.0.5", "A")
}

func TestSharedAddressIsNotUsed(t *testing.T) {
	d, _ := newDirectory()
	announce(d, "A1", "host-a", "A", "10.0.0.5")
	announce(d, "B2", "host-b", "B", "10.0.0.5")
	wantName(t, d, "x", "10.0.0.5", "")
	wantName(t, d, "host-a", "10.0.0.5", "A")
	wantName(t, d, "host-b", "10.0.0.5", "B")

	// The outdated device reports its new address: unique again.
	announce(d, "A1", "host-a", "A", "10.0.0.7")
	wantName(t, d, "x", "10.0.0.5", "B")
	wantName(t, d, "x", "10.0.0.7", "A")
}

func TestSharedHostnameLastWins(t *testing.T) {
	d, log := newDirectory()
	announce(d, "A1", "host", "First", "10.0.0.5")
	announce(d, "B2", "HOST", "Second", "10.0.0.5")
	wantName(t, d, "host", "", "Second")
	wantName(t, d, "x", "10.0.0.5", "Second") // a replaced device does not block the address
	if !strings.Contains(log.String(), "same hostname") {
		t.Errorf("no warning: %s", log)
	}
	announce(d, "A1", "host", "First", "10.0.0.5")
	wantName(t, d, "host", "", "First")
	d.HandleDiscovery("tasmota/discovery/A1/config", nil)
	wantName(t, d, "host", "", "Second")
}

func TestConcurrentUse(t *testing.T) {
	d := NewDirectory(slog.New(slog.DiscardHandler))
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for n := range 200 {
				announce(d, fmt.Sprint(i), fmt.Sprintf("host-%d", i), fmt.Sprint(n), fmt.Sprintf("10.0.0.%d", i+1))
			}
		})
		wg.Go(func() {
			for range 200 {
				d.Lookup(fmt.Sprintf("host-%d", i), "10.0.0.1")
				d.Len()
			}
		})
	}
	wg.Wait()
	if d.Len() != 4 {
		t.Errorf("Len = %d, want 4", d.Len())
	}
}
