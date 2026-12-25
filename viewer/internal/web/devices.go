// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/devices"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

// The device directory (Tasmota discovery via MQTT) travels in the request context like
// the base path, so that every message row, also the rows of the live
// stream, can show the device name without new template parameters.

type devicesKey struct{}

// withDevices puts the device directory into the request context.
func withDevices(directory *devices.Directory, next http.Handler) http.Handler {
	if directory == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), devicesKey{}, directory)))
	})
}

// devicesEnabled reports whether device names are configured (MQTT_BROKER).
// It must not depend on the number of devices: they can arrive after a page
// was rendered, and the rows of its live stream would then have one column
// more than the table header.
func devicesEnabled(ctx context.Context) bool {
	directory, _ := ctx.Value(devicesKey{}).(*devices.Directory)
	return directory != nil
}

// deviceOf returns the known device of a message.
func deviceOf(ctx context.Context, message store.Message) (devices.Device, bool) {
	directory, _ := ctx.Value(devicesKey{}).(*devices.Directory)
	return directory.Lookup(message.Hostname, message.Sender)
}

// deviceName is the device name of a message, "" if the device is unknown.
func deviceName(ctx context.Context, message store.Message) string {
	device, _ := deviceOf(ctx, message)
	return device.DeviceName
}

// messageMeta is the secondary line of a message row below 56.25rem (M-4):
// device (with MQTT_BROKER), facility and tag, joined by " · ".
func messageMeta(ctx context.Context, message store.Message) string {
	parts := make([]string, 0, 3)
	if devicesEnabled(ctx) {
		if name := deviceName(ctx, message); name != "" {
			parts = append(parts, name)
		}
	}
	parts = append(parts, facilityName(message.Facility))
	if message.Tag != "" {
		parts = append(parts, message.Tag)
	}
	return strings.Join(parts, " · ")
}

// hostDeviceName is the device name of a host of the hosts page, "" if the
// device is unknown.
func hostDeviceName(ctx context.Context, hostname, sender string) string {
	return deviceName(ctx, store.Message{Hostname: hostname, Sender: sender})
}

// deviceNote describes the known device of a message for the detail page:
// address and firmware from the discovery message, e.g. "192.168.1.94 · firmware 16.0.0".
func deviceNote(ctx context.Context, message store.Message) string {
	device, ok := deviceOf(ctx, message)
	if !ok {
		return ""
	}
	var parts []string
	if device.IPAddress != "" {
		parts = append(parts, device.IPAddress)
	}
	if device.Firmware != "" {
		parts = append(parts, "firmware "+device.Firmware)
	}
	return strings.Join(parts, " · ")
}
