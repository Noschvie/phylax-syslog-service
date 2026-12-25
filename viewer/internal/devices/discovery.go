// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package devices

import (
	"bytes"
	"encoding/json"
	"strings"
)

// DiscoveryFilter is the topic filter of the Tasmota discovery messages,
// tasmota/discovery/<MAC>/config. They are retained, so the broker delivers
// all devices after every connect, also those that are offline.
const DiscoveryFilter = "tasmota/discovery/+/config"

// discoveryMessage holds the fields of a discovery message the viewer uses.
type discoveryMessage struct {
	Hostname   string `json:"hn"`
	DeviceName string `json:"dn"`
	IPAddress  string `json:"ip"`
	Firmware   string `json:"sw"`
}

// HandleDiscovery applies a discovery message. An empty payload means that
// the retained message was deleted and removes the device. An invalid message
// is logged and skipped; the device keeps its last valid state.
func (d *Directory) HandleDiscovery(topic string, payload []byte) {
	if len(bytes.TrimSpace(payload)) == 0 {
		d.remove(topic)
		return
	}
	var msg discoveryMessage
	if err := json.Unmarshal(payload, &msg); err != nil {
		d.logger.Warn("invalid Tasmota discovery message", "topic", topic, "error", err.Error())
		return
	}
	hostname := strings.TrimSpace(msg.Hostname)
	if hostname == "" {
		d.logger.Warn("Tasmota discovery message without hostname", "topic", topic)
		return
	}
	d.set(topic, Device{
		Hostname:   hostname,
		DeviceName: strings.TrimSpace(msg.DeviceName),
		IPAddress:  normalizeIP(msg.IPAddress),
		Firmware:   strings.TrimSpace(msg.Firmware),
	})
}
