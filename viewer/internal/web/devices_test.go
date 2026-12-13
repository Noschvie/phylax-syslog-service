// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/devices"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

// testDevices matches hosts of the contract fixture: tasmota-A1B2C3 by
// hostname, the unparsed message of 192.168.1.30 by address.
const testDevices = `{
  "version": 1,
  "devices": [
    {"hostname": "tasmota-A1B2C3", "device_name": "Garden Control", "ip_address": "192.168.1.22", "firmware": "16.0.0"},
    {"hostname": "tasmota-0000AA-0001", "device_name": "Old Display", "ip_address": "192.168.1.30"}
  ]
}`

func testDirectory(t *testing.T) *devices.Directory {
	t.Helper()
	path := filepath.Join(t.TempDir(), "devices.json")
	if err := os.WriteFile(path, []byte(testDevices), 0o644); err != nil {
		t.Fatal(err)
	}
	d, err := devices.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// contextWithDevices returns the request context the handler builds.
func contextWithDevices(directory *devices.Directory) context.Context {
	var ctx context.Context
	withDevices(directory, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctx = r.Context()
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	return ctx
}

func renderRow(t *testing.T, ctx context.Context, m store.Message) (head, row string) {
	t.Helper()
	var b strings.Builder
	if err := messageHead("CET").Render(ctx, &b); err != nil {
		t.Fatal(err)
	}
	head = b.String()
	b.Reset()
	if err := messageRow(m, time.UTC, detailLink(m.ID), "/messages?host=x", false, false).Render(ctx, &b); err != nil {
		t.Fatal(err)
	}
	return head, b.String()
}

func TestMessageRowDeviceColumn(t *testing.T) {
	message := store.Message{ID: 7, Hostname: "tasmota-A1B2C3", Sender: "192.168.1.22", Severity: 6, Text: "hello"}

	head, row := renderRow(t, contextWithDevices(nil), message)
	if strings.Contains(head, "DEVICE") || strings.Contains(row, "col-device") {
		t.Errorf("device column without device file:\n%s\n%s", head, row)
	}

	head, row = renderRow(t, contextWithDevices(&devices.Directory{}), message)
	if strings.Contains(head, "DEVICE") || strings.Contains(row, "col-device") {
		t.Errorf("device column without loaded devices:\n%s\n%s", head, row)
	}

	ctx := contextWithDevices(testDirectory(t))
	head, row = renderRow(t, ctx, message)
	if !strings.Contains(head, `<th>HOST</th><th class="col-device">DEVICE NAME</th><th>SEVERITY</th>`) {
		t.Errorf("device header missing or misplaced: %s", head)
	}
	if !strings.Contains(row, `</a></td><td class="col-device">Garden Control</td><td class="col-severity">`) {
		t.Errorf("device name missing or misplaced: %s", row)
	}

	// Unknown hosts keep the column, with an empty cell.
	_, row = renderRow(t, ctx, store.Message{ID: 8, Hostname: "router", Sender: "192.168.1.5"})
	if !strings.Contains(row, `<td class="col-device"></td>`) {
		t.Errorf("unknown host: %s", row)
	}
}

func TestPagesShowDeviceNames(t *testing.T) {
	h := NewHandler(Dependencies{
		Store:    fixtureStore(t),
		Service:  service.New(""),
		Location: time.UTC,
		Devices:  testDirectory(t),
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:      func() time.Time { return fixtureNow },
	})

	_, body := get(t, h, "/messages")
	assertContains(t, body,
		`<th class="col-device">DEVICE NAME</th>`,
		`<td class="col-device">Garden Control</td>`,
		`<td class="col-device">Old Display</td>`, // unparsed message, found by address
	)

	_, body = get(t, h, "/")
	// Top five of the fixture: tasmota-A1B2C3 is sixth, the fallback host
	// 192.168.1.30 is found by its address.
	assertContains(t, body, `<span class="host-device">Old Display</span>`)

	_, body = get(t, h, "/hosts")
	assertContains(t, body,
		`<th class="col-device" data-sort-type="text"><button type="button" class="sort-btn">DEVICE NAME</button></th>`,
		// The device name links to the same messages as the hostname (M-7).
		`<td class="col-host" data-sort="tasmota-A1B2C3"><a href="/messages?host=tasmota-A1B2C3&amp;range=15m">tasmota-A1B2C3</a> <span class="tag-label">tasmota</span> </td><td class="col-device"><a href="/messages?host=tasmota-A1B2C3&amp;range=15m">Garden Control</a></td>`,
		`<td class="col-device"><a href="/messages?host=192.168.1.30&amp;range=15m">Old Display</a></td>`,
		// A host without a device name: a dash, no link.
		`data-tag-toggle="router"><svg`, `</button></td><td class="col-device">–</td>`,
		// tag rows keep the device column, empty
		`aria-label="Messages of router with tag dnsmasq">dnsmasq</a> <span class="cell-sub tag-phone-meta">1 message · 20 min ago</span></td><td class="col-device"></td>`,
	)

	_, body = get(t, h, "/messages?host=tasmota-A1B2C3")
	id := regexp.MustCompile(`href="/messages/(\d+)[?"]`).FindStringSubmatch(body)
	if id == nil {
		t.Fatal("no detail link for tasmota-A1B2C3")
	}
	_, body = get(t, h, "/messages/"+id[1])
	assertContains(t, body, `<dt>Device</dt><dd>Garden Control <span class="field-note">192.168.1.22 · firmware 16.0.0</span></dd>`)

	_, body = get(t, h, "/messages?host=router")
	id = regexp.MustCompile(`href="/messages/(\d+)[?"]`).FindStringSubmatch(body)
	if id == nil {
		t.Fatal("no detail link for router")
	}
	if _, body = get(t, h, "/messages/"+id[1]); strings.Contains(body, "<dt>Device</dt>") {
		t.Error("detail page of an unknown device shows a device field")
	}
}

func TestPagesHideDeviceColumnWithoutLoadedDevices(t *testing.T) {
	h := NewHandler(Dependencies{
		Store:    fixtureStore(t),
		Service:  service.New(""),
		Location: time.UTC,
		Devices:  &devices.Directory{},
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:      func() time.Time { return fixtureNow },
	})

	for _, path := range []string{"/messages", "/live", "/hosts"} {
		_, body := get(t, h, path)
		if strings.Contains(body, "DEVICE NAME") || strings.Contains(body, "col-device") {
			t.Errorf("%s shows device column without loaded devices", path)
		}
	}
}
