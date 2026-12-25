// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package devices maps syslog hosts to Tasmota devices, so that the viewer
// can show a readable device name next to the hostname. The devices announce
// themselves via MQTT with retained discovery messages (discovery.go).
package devices

import (
	"log/slog"
	"net"
	"strings"
	"sync"
	"sync/atomic"
)

// Device is a device known from its discovery message.
type Device struct {
	// Hostname is the name the device sends in its syslog messages,
	// e.g. "tasmota-9FBF00-7936".
	Hostname string
	// DeviceName is the readable name, Tasmota's "Device name".
	DeviceName string
	// IPAddress identifies messages whose hostname could not be parsed (the
	// service then stores the sender address as hostname). May be empty.
	IPAddress string
	Firmware  string
}

// Directory looks devices up by hostname or IP address. It is safe for
// concurrent use: lookups read an immutable index that every change replaces.
// A nil Directory is valid and knows no devices, so callers need no extra
// check when the feature is disabled.
type Directory struct {
	logger *slog.Logger
	index  atomic.Pointer[index]

	mu      sync.Mutex
	entries map[string]entry // by discovery topic, i.e. by MAC address
	seq     uint64
}

type entry struct {
	device Device
	seq    uint64 // order of arrival; the newest wins a shared hostname
}

type index struct {
	byHost map[string]Device
	byIP   map[string]Device
}

// NewDirectory returns an empty directory.
func NewDirectory(logger *slog.Logger) *Directory {
	d := &Directory{logger: logger, entries: map[string]entry{}}
	d.index.Store(&index{})
	return d
}

// Lookup returns the device of a message. hostname is the stored hostname
// (matched case-insensitively), sender the sender address of the message
// ("192.168.1.92" or "192.168.1.92:514"). The hostname wins; the address is
// the fallback for messages without a parsable hostname.
func (d *Directory) Lookup(hostname, sender string) (Device, bool) {
	if d == nil {
		return Device{}, false
	}
	idx := d.index.Load()
	if device, ok := idx.byHost[strings.ToLower(hostname)]; ok {
		return device, true
	}
	for _, value := range []string{sender, hostname} {
		if ip := normalizeIP(value); ip != "" {
			if device, ok := idx.byIP[ip]; ok {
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
	return len(d.index.Load().byHost)
}

// set stores the device announced on a discovery topic.
func (d *Directory) set(topic string, device Device) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for other, e := range d.entries {
		if other != topic && strings.EqualFold(e.device.Hostname, device.Hostname) {
			d.logger.Warn("several Tasmota devices announce the same hostname, using the last one",
				"hostname", device.Hostname, "topic", topic, "otherTopic", other)
		}
	}
	previous, known := d.entries[topic]
	d.seq++
	d.entries[topic] = entry{device: device, seq: d.seq}
	d.rebuild()
	// Retained messages arrive again after every reconnect: log changes only.
	if !known || previous.device != device {
		d.logger.Info("Tasmota device discovered", "hostname", device.Hostname,
			"deviceName", device.DeviceName, "ipAddress", device.IPAddress, "firmware", device.Firmware)
	}
}

// remove forgets the device announced on a discovery topic.
func (d *Directory) remove(topic string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if e, ok := d.entries[topic]; ok {
		delete(d.entries, topic)
		d.rebuild()
		d.logger.Info("Tasmota device removed", "hostname", e.device.Hostname)
	}
}

// rebuild replaces the index; d.mu is held. An address used by several hosts
// (an outdated retained message after a DHCP change) is left out, because it
// could show the wrong name.
func (d *Directory) rebuild() {
	newest := make(map[string]entry, len(d.entries))
	for _, e := range d.entries {
		key := strings.ToLower(e.device.Hostname)
		if other, ok := newest[key]; !ok || e.seq > other.seq {
			newest[key] = e
		}
	}
	idx := &index{
		byHost: make(map[string]Device, len(newest)),
		byIP:   make(map[string]Device, len(newest)),
	}
	uses := make(map[string]int, len(newest))
	for key, e := range newest {
		idx.byHost[key] = e.device
		if ip := e.device.IPAddress; ip != "" {
			uses[ip]++
			idx.byIP[ip] = e.device
		}
	}
	for ip, n := range uses {
		if n > 1 {
			delete(idx.byIP, ip)
		}
	}
	d.index.Store(idx)
}

// normalizeIP returns the canonical form of an IP address, with or without
// port; "" if value is no address.
func normalizeIP(value string) string {
	value = strings.TrimSpace(value)
	if host, _, err := net.SplitHostPort(value); err == nil {
		value = host
	}
	ip := net.ParseIP(strings.Trim(value, "[]"))
	if ip == nil || ip.IsUnspecified() {
		return ""
	}
	return ip.String()
}
