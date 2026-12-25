// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/devices"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/mqtt"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
)

func TestServicePageMQTTStates(t *testing.T) {
	const address = "mqtt://broker.example.com:1883"
	s := fixtureStore(t)
	since := fixtureNow.Add(-time.Hour)
	stamp := " since " + since.UTC().Format(dateLayout)
	known := testDirectory(t)

	for _, tc := range []struct {
		name      string
		state     *mqtt.State
		directory *devices.Directory
		indicator string
		want      []string
		not       string
	}{
		{"not configured", nil, nil, "muted", []string{"Not configured", "Set MQTT_BROKER"}, "since"},
		{"connecting", &mqtt.State{Phase: mqtt.Connecting, Since: since}, emptyDirectory(), "muted",
			[]string{"Connecting", address}, "since"},
		{"connected", &mqtt.State{Phase: mqtt.Connected, Since: since}, known, "",
			[]string{"Connected<", "2 devices", address, "Connected" + stamp}, "SetOption19"},
		{"devices still arriving", &mqtt.State{Phase: mqtt.Connected, Since: fixtureNow.Add(-time.Second)}, emptyDirectory(), "",
			[]string{"Connected<", "0 devices"}, "SetOption19"},
		{"no devices", &mqtt.State{Phase: mqtt.Connected, Since: since}, emptyDirectory(), "degraded",
			[]string{"No devices", devices.DiscoveryFilter, "SetOption19 0", "Connected" + stamp}, "0 devices"},
		{"subscription failed", &mqtt.State{Phase: mqtt.Connected, Since: since, SubscribeError: "not authorized"}, emptyDirectory(), "degraded",
			[]string{"Subscription failed", "not authorized"}, "SetOption19"},
		{"disconnected", &mqtt.State{Phase: mqtt.Disconnected, Since: since, Error: "connection refused"}, known, "fail",
			[]string{"Disconnected<", "connection refused", "2 devices still known", "Disconnected" + stamp}, "SetOption19"},
		{"never connected", &mqtt.State{Phase: mqtt.Disconnected, Since: since, Error: "connection refused"}, emptyDirectory(), "fail",
			[]string{"Disconnected<", "connection refused"}, "still known"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			deps := Dependencies{
				Store:    s,
				Service:  service.New(""),
				Location: time.UTC,
				Devices:  tc.directory,
				Logger:   slog.New(slog.DiscardHandler),
				Now:      func() time.Time { return fixtureNow },
			}
			if tc.state != nil {
				tc.state.Broker = address
				deps.MQTT = func() mqtt.State { return *tc.state }
			}
			_, body := get(t, NewHandler(deps), "/service")
			_, tile, ok := strings.Cut(body, `aria-label="MQTT broker status"`)
			if !ok {
				t.Fatal("no MQTT tile")
			}
			tile, _, _ = strings.Cut(tile, "</article>")
			assertContains(t, tile, tc.want...)
			if strings.Contains(tile, tc.not) {
				t.Errorf("tile contains %q: %s", tc.not, tile)
			}
			_, class, _ := strings.Cut(tile, `class="status-indicator`)
			class, _, _ = strings.Cut(class, `"`)
			if strings.TrimSpace(class) != tc.indicator {
				t.Errorf("indicator = %q, want %q", class, tc.indicator)
			}
		})
	}
}
