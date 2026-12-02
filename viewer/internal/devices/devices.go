// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package devices maps syslog hosts to known devices, e.g. the Tasmota
// devices of a fleet, so that the viewer can show a readable device name
// next to the hostname. The list comes from a JSON file (DEVICES_FILE) that
// the viewer reads once at start-up.
package devices

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
)

// Device is one entry of the device file.
type Device struct {
	// Hostname is the name the device sends in its syslog messages,
	// e.g. "tasmota-9FBF00-7936". Required and unique (case-insensitive).
	Hostname string `json:"hostname"`
	// DeviceName is the readable name, e.g. Tasmota's "Device name".
	DeviceName string `json:"device_name"`
	// IPAddress is optional; it identifies messages whose hostname could not
	// be parsed (the service then stores the sender address as hostname).
	IPAddress string `json:"ip_address,omitempty"`
	Firmware  string `json:"firmware,omitempty"`
	MACSuffix string `json:"mac_suffix,omitempty"`
}

// file is the JSON document; unknown fields are ignored.
type file struct {
	Version int      `json:"version"`
	Devices []Device `json:"devices"`
}

// fileVersion is the version of the file format this viewer reads.
const fileVersion = 1

// Directory looks devices up by hostname or IP address. It does not change
// after Load. A nil Directory is valid and knows no devices, so callers need
// no extra check when the feature is disabled.
type Directory struct {
	byHost map[string]Device
	byIP   map[string]Device
}

// Load reads the device file at path. An empty path returns nil (feature
// disabled). On error Load returns an empty directory together with the
// error, so that the viewer can start without device names.
func Load(path string) (*Directory, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return &Directory{}, fmt.Errorf("device file %s: %w", path, err)
	}
	directory, err := parse(data)
	if err != nil {
		return &Directory{}, fmt.Errorf("device file %s: %w", path, err)
	}
	return directory, nil
}

// Lookup returns the device of a message. hostname is the stored hostname
// (matched case-insensitively), sender the sender address of the message
// ("192.168.1.92" or "192.168.1.92:514"). The hostname wins; the address is
// the fallback for messages without a parsable hostname.
func (d *Directory) Lookup(hostname, sender string) (Device, bool) {
	if d == nil {
		return Device{}, false
	}
	if device, ok := d.byHost[strings.ToLower(hostname)]; ok {
		return device, true
	}
	for _, value := range []string{sender, hostname} {
		if ip := normalizeIP(value); ip != "" {
			if device, ok := d.byIP[ip]; ok {
				return device, true
			}
		}
	}
	return Device{}, false
}

// Len is the number of known devices.
func (d *Directory) Len() int {
	if d == nil {
		return 0
	}
	return len(d.byHost)
}

// parse validates the document and builds the two indexes.
func parse(data []byte) (*Directory, error) {
	var doc file
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if doc.Version != fileVersion {
		return nil, fmt.Errorf("unsupported version %d (want %d)", doc.Version, fileVersion)
	}
	d := &Directory{
		byHost: make(map[string]Device, len(doc.Devices)),
		byIP:   make(map[string]Device, len(doc.Devices)),
	}
	var errs []error
	for i, device := range doc.Devices {
		device.Hostname = strings.TrimSpace(device.Hostname)
		device.DeviceName = strings.TrimSpace(device.DeviceName)
		device.IPAddress = strings.TrimSpace(device.IPAddress)
		if device.Hostname == "" {
			errs = append(errs, fmt.Errorf("devices[%d]: hostname is empty", i))
			continue
		}
		key := strings.ToLower(device.Hostname)
		if _, dup := d.byHost[key]; dup {
			errs = append(errs, fmt.Errorf("devices[%d]: hostname %q appears more than once", i, device.Hostname))
			continue
		}
		if device.IPAddress != "" {
			ip := normalizeIP(device.IPAddress)
			if ip == "" {
				errs = append(errs, fmt.Errorf("devices[%d] (%s): ip_address %q is not an IP address", i, device.Hostname, device.IPAddress))
				continue
			}
			if other, dup := d.byIP[ip]; dup {
				errs = append(errs, fmt.Errorf("devices[%d] (%s): ip_address %s is also used by %s", i, device.Hostname, ip, other.Hostname))
				continue
			}
			device.IPAddress = ip
			d.byIP[ip] = device
		}
		d.byHost[key] = device
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return d, nil
}

// normalizeIP returns the canonical form of an IP address, with or without
// port; "" if value is no address.
func normalizeIP(value string) string {
	value = strings.TrimSpace(value)
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	ip := net.ParseIP(strings.Trim(value, "[]"))
	if ip == nil {
		return ""
	}
	return ip.String()
}
