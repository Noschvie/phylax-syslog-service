// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"database/sql"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"time"
)

// The demo data of the README screenshots (e2e/readme): an invented home with
// Tasmota devices, a router and a NAS. No real names or addresses.

const (
	demoMessageDays = 14 // days with stored messages
	demoStatsDays   = 31 // days in the daily chart
)

// demoText returns a message with its severity.
type demoText func(r *rand.Rand, at time.Time) (int, string)

type demoHost struct {
	name, sender, tag string
	facility          int
	perDay            float64
	texts             []demoText
}

func info(format string) demoText {
	return func(*rand.Rand, time.Time) (int, string) { return 6, format }
}

func demoState(topic string) demoText {
	return func(r *rand.Rand, at time.Time) (int, string) {
		return 6, fmt.Sprintf(`MQT: tele/%s/STATE = {"Time":"%s","Uptime":"%dT%02d:%02d:09","Heap":%d,"POWER":"%s","Wifi":{"AP":1,"SSId":"home","Channel":6,"RSSI":%d,"Signal":-%d}}`,
			topic, at.Format("2006-01-02T15:04:05"), 3+r.IntN(20), at.Hour(), at.Minute(), 22+r.IntN(6),
			[]string{"ON", "OFF"}[r.IntN(2)], 60+r.IntN(36), 52+r.IntN(20))
	}
}

func demoEnergy(topic string, watts int) demoText {
	return func(r *rand.Rand, at time.Time) (int, string) {
		power := watts/2 + r.IntN(watts)
		return 6, fmt.Sprintf(`MQT: tele/%s/SENSOR = {"Time":"%s","ENERGY":{"Total":%.3f,"Today":%.3f,"Power":%d,"Voltage":%d,"Current":%.3f}}`,
			topic, at.Format("2006-01-02T15:04:05"), 412+float64(at.YearDay()), float64(at.Hour())*0.21, power, 228+r.IntN(6), float64(power)/230)
	}
}

func demoClimate(topic string) demoText {
	return func(r *rand.Rand, at time.Time) (int, string) {
		return 6, fmt.Sprintf(`MQT: tele/%s/SENSOR = {"Time":"%s","SCD40":{"CarbonDioxide":%d,"Temperature":%.1f,"Humidity":%.1f},"TempUnit":"C"}`,
			topic, at.Format("2006-01-02T15:04:05"), 520+r.IntN(500), 19+r.Float64()*4, 38+r.Float64()*14)
	}
}

func demoPower(topic string) demoText {
	return func(r *rand.Rand, _ time.Time) (int, string) {
		return 6, fmt.Sprintf(`MQT: stat/%s/RESULT = {"POWER":"%s"}`, topic, []string{"ON", "OFF"}[r.IntN(2)])
	}
}

// rare returns text instead of usual in one of n messages.
func rare(n, severity int, text string, usual demoText) demoText {
	return func(r *rand.Rand, at time.Time) (int, string) {
		if r.IntN(n) == 0 {
			return severity, text
		}
		return usual(r, at)
	}
}

// Tasmota sends its log levels as error, informational and debug, so its
// devices have no warnings.
const berryError = "BRY: Exception> 'attribute_error' - the 'nil' object has no property 'temperature'"

// Host names and addresses match e2e/readme/discovery.json.
var demoHosts = []demoHost{
	{"tasmota-5C1A20-6688", "192.168.1.41", "tasmota", 16, 310, []demoText{demoEnergy("washing-machine", 900), demoState("washing-machine"), demoPower("washing-machine")}},
	{"tasmota-7E03B4-0948", "192.168.1.42", "tasmota", 16, 260, []demoText{demoEnergy("heat-pump", 1800), rare(60, 6, "MQT: Connect failed to broker.home:1883, rc -2. Retry in 10 sec", demoState("heat-pump"))}},
	{"tasmota-A41F0C-7948", "192.168.1.43", "tasmota", 16, 220, []demoText{demoClimate("office"), demoState("office")}},
	{"tasmota-2B96D8-5848", "192.168.1.44", "tasmota", 16, 190, []demoText{demoState("garden-pump"), demoPower("garden-pump"), rare(25, 6, "WIF: Connect failed with AP timeout", info("RUL: TIME#MINUTE=360 performs \"Power1 1\""))}},
	{"tasmota-C80E51-3665", "192.168.1.45", "tasmota", 16, 150, []demoText{demoPower("living-room-lamp"), demoState("living-room-lamp"), info(`MQT: stat/living-room-lamp/RESULT = {"POWER":"ON","Dimmer":60,"CT":326}`)}},
	{"tasmota-19D7E2-6114", "192.168.1.46", "tasmota", 16, 140, []demoText{rare(12, 3, berryError, demoClimate("bedroom")), demoState("bedroom")}},
	{"tasmota-F0427A-0634", "192.168.1.47", "tasmota", 16, 90, []demoText{info(`MQT: stat/hallway-light/RESULT = {"Button1":{"Action":"SINGLE"}}`), demoPower("hallway-light"), demoState("hallway-light")}},
	{"tasmota-63BB9E-7070", "192.168.1.48", "tasmota", 16, 60, []demoText{demoState("garage-door"), info(`MQT: stat/garage-door/RESULT = {"Switch1":{"Action":"OFF"}}`)}},
	{"router", "192.168.1.1", "dnsmasq", 3, 170, []demoText{info("DHCPACK(br-lan) 192.168.1.43 tasmota-A41F0C-7948"), info("DHCPREQUEST(br-lan) 192.168.1.45"), rare(30, 4, "possible DNS-rebind attack detected: printer.example", info("query[A] pool.ntp.org from 192.168.1.41"))}},
	{"nas", "192.168.1.10", "systemd", 3, 80, []demoText{info("Started Daily backup."), info("Finished Clean up of temporary files."), rare(5, 4, "backup.service: Failed with result 'exit-code'.", info("Starting Rotate log files..."))}},
}

// demo writes the demo data into a copy of the fixture, with the newest
// message a few seconds old. The same seed gives the same messages.
func demo(fixture, target string) error {
	if err := prepare(fixture, target); err != nil {
		return err
	}
	db, err := open(target)
	if err != nil {
		return err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"messages", "hosts", "host_tags", "message_stats_hourly", "message_stats_history"} {
		if _, err := tx.Exec("DELETE FROM " + table); err != nil {
			return err
		}
	}
	if err := demoMessages(tx, time.Now().UTC(), rand.New(rand.NewPCG(1, 2))); err != nil {
		return err
	}
	return tx.Commit()
}

func demoMessages(tx *sql.Tx, now time.Time, r *rand.Rand) error {
	type message struct {
		at       time.Time
		host     demoHost
		severity int
		text     string
	}
	var messages []message
	midnight := now.Truncate(24 * time.Hour)
	activity := make([]float64, demoStatsDays) // some days are busier than others
	for day := range activity {
		activity[day] = 0.6 + 0.7*r.Float64()
	}
	for _, host := range demoHosts {
		for day := range demoStatsDays {
			start := midnight.AddDate(0, 0, -day)
			count := int(host.perDay * activity[day])
			for range count {
				// More activity during the day than at night.
				hour := 13 + 6*r.NormFloat64()
				at := start.Add(time.Duration(math.Mod(hour+48, 24) * float64(time.Hour)))
				if at.After(now) {
					continue
				}
				severity, text := host.texts[r.IntN(len(host.texts))](r, at)
				if day < demoMessageDays {
					messages = append(messages, message{at, host, severity, text})
				} else if _, err := tx.Exec(`INSERT INTO message_stats_history (bucket, hostname, severity, count) VALUES (?, ?, ?, 1)
					ON CONFLICT (bucket, hostname, severity) DO UPDATE SET count = count + 1`,
					at.Truncate(time.Hour).UnixMilli(), host.name, severity); err != nil {
					return err
				}
			}
		}
	}
	// The visible top of the lists: a mix of all hosts in the last minutes.
	for i := range 60 {
		host := demoHosts[(i*7)%len(demoHosts)]
		at := now.Add(-time.Duration(3+i*8) * time.Second).Add(-time.Duration(r.IntN(4000)) * time.Millisecond)
		severity, text := host.texts[(i/3)%len(host.texts)](r, at)
		switch i {
		case 3:
			host, severity, text = demoHosts[5], 3, berryError
		case 8:
			host, severity, text = demoHosts[9], 4, "backup.service: Failed with result 'exit-code'."
		}
		messages = append(messages, message{at, host, severity, text})
	}
	slices.SortFunc(messages, func(a, b message) int { return a.at.Compare(b.at) })

	for _, m := range messages {
		at := m.at.UnixMilli()
		if _, err := tx.Exec(`INSERT INTO messages (received_at, timestamp, sender, hostname, facility, severity, tag, message, format)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'rfc5424')`, at, at, m.host.sender, m.host.name, m.host.facility, m.severity, m.host.tag, m.text); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO hosts (hostname, sender, first_seen, last_seen, message_count, last_severity)
			VALUES (?, ?, ?, ?, 1, ?)
			ON CONFLICT (hostname) DO UPDATE SET last_seen = excluded.last_seen,
			  message_count = message_count + 1, last_severity = excluded.last_severity`,
			m.host.name, m.host.sender, at, at, m.severity); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO host_tags (hostname, tag, first_seen, last_seen, message_count)
			VALUES (?, ?, ?, ?, 1)
			ON CONFLICT (hostname, tag) DO UPDATE SET last_seen = excluded.last_seen,
			  message_count = message_count + 1`, m.host.name, m.host.tag, at, at); err != nil {
			return err
		}
	}
	return nil
}
