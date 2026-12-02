// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package devices

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `{
  "version": 1,
  "generated": "2026-12-02",
  "devices": [
    {"hostname": "tasmota-9FBF00-7936", "device_name": "Top 24 Raumklima, SCD41", "ip_address": "192.168.1.94", "firmware": "16.0.0", "mac_suffix": "9F:BF:00"},
    {"hostname": "tasmota-29CA50-2640-eth", "device_name": "Tasmota S3 ETH am Zaun", "ip_address": "192.168.7.233"},
    {"hostname": "nas", "device_name": "Storage"}
  ]
}`

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newDirectory(t *testing.T, content string) (*Directory, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "devices.json")
	writeFile(t, path, content)
	return Load(path)
}

func TestLookup(t *testing.T) {
	d, err := newDirectory(t, sample)
	if err != nil {
		t.Fatal(err)
	}
	if d.Len() != 3 {
		t.Fatalf("Len = %d, want 3", d.Len())
	}
	tests := []struct {
		name, hostname, sender, want string
	}{
		{"hostname", "tasmota-9FBF00-7936", "10.9.9.9", "Top 24 Raumklima, SCD41"},
		{"hostname case-insensitive", "TASMOTA-9fbf00-7936", "", "Top 24 Raumklima, SCD41"},
		{"hostname with suffix", "tasmota-29CA50-2640-eth", "", "Tasmota S3 ETH am Zaun"},
		{"sender address", "unknown", "192.168.7.233", "Tasmota S3 ETH am Zaun"},
		{"sender address with port", "unknown", "192.168.1.94:514", "Top 24 Raumklima, SCD41"},
		{"fallback hostname is the address", "192.168.1.94", "", "Top 24 Raumklima, SCD41"},
		{"without address", "nas", "", "Storage"},
		{"unknown", "router", "192.168.1.5", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			device, ok := d.Lookup(tt.hostname, tt.sender)
			if ok != (tt.want != "") || device.DeviceName != tt.want {
				t.Errorf("Lookup(%q, %q) = %q, %v; want %q", tt.hostname, tt.sender, device.DeviceName, ok, tt.want)
			}
		})
	}
	if device, _ := d.Lookup("tasmota-9FBF00-7936", ""); device.Firmware != "16.0.0" || device.MACSuffix != "9F:BF:00" {
		t.Errorf("optional fields not read: %+v", device)
	}
}

func TestNilDirectory(t *testing.T) {
	d, err := Load("")
	if d != nil || err != nil {
		t.Fatalf("Load(\"\") = %v, %v; want nil, nil", d, err)
	}
	if _, ok := d.Lookup("tasmota-9FBF00-7936", "192.168.1.94"); ok {
		t.Error("nil directory found a device")
	}
	if d.Len() != 0 {
		t.Error("nil directory is not empty")
	}
}

func TestInvalidFiles(t *testing.T) {
	tests := map[string]struct{ content, wantErr string }{
		"not JSON":          {`{`, "invalid JSON"},
		"wrong version":     {`{"version": 2, "devices": []}`, "unsupported version 2"},
		"missing version":   {`{"devices": []}`, "unsupported version 0"},
		"empty hostname":    {`{"version": 1, "devices": [{"device_name": "x"}]}`, "hostname is empty"},
		"duplicate host":    {`{"version": 1, "devices": [{"hostname": "a"}, {"hostname": "A"}]}`, `hostname "A" appears more than once`},
		"bad address":       {`{"version": 1, "devices": [{"hostname": "a", "ip_address": "192.168.1"}]}`, "is not an IP address"},
		"duplicate address": {`{"version": 1, "devices": [{"hostname": "a", "ip_address": "10.0.0.5"}, {"hostname": "b", "ip_address": "10.0.0.5"}]}`, "also used by a"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			d, err := newDirectory(t, tt.content)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("error = %v, want %q", err, tt.wantErr)
			}
			if d == nil || d.Len() != 0 {
				t.Fatal("an invalid file must give an empty, usable directory")
			}
		})
	}
}

func TestMissingFile(t *testing.T) {
	d, err := Load(filepath.Join(t.TempDir(), "devices.json"))
	if err == nil || !strings.Contains(err.Error(), "no such file") {
		t.Fatalf("error = %v, want a missing-file error", err)
	}
	if d == nil || d.Len() != 0 {
		t.Fatal("a missing file must give an empty, usable directory")
	}
}
