// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

func renderMessageRow(t *testing.T, ctx context.Context, m store.Message, expandable bool) string {
	t.Helper()
	var b strings.Builder
	if err := messageRow(m, time.UTC, detailLink(m.ID), "/messages?host=x", false, expandable).Render(ctx, &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

var rowMessage = store.Message{
	ID:         9,
	ReceivedAt: time.Date(2026, 12, 6, 6, 40, 48, 751e6, time.UTC),
	Hostname:   "tasmota-A1B2C3",
	Sender:     "192.168.1.22",
	Severity:   3,
	Facility:   16,
	Tag:        "tasmota",
	Text:       "first line\nsecond line",
}

// The date is a span of its own, so phones can leave it out (M-4a); on wider
// screens the time reads as before.
func TestMessageRowTimeSplitsDateAndClock(t *testing.T) {
	row := renderMessageRow(t, contextWithDevices(nil), rowMessage, false)
	assertContains(t, row, `<span class="t-date">2026-12-06 </span>06:40:48.751</time>`)
}

// Facility and tag also form the secondary line below the message (M-4),
// with the device first when device names are enabled.
func TestMessageRowSecondaryLine(t *testing.T) {
	row := renderMessageRow(t, contextWithDevices(nil), rowMessage, false)
	assertContains(t, row, `<span class="msg-meta">local0 · tasmota</span>`)

	row = renderMessageRow(t, contextWithDevices(testDirectory(t)), rowMessage, false)
	assertContains(t, row, `<span class="msg-meta">Garden Control · local0 · tasmota</span>`)

	untagged := rowMessage
	untagged.Tag = ""
	row = renderMessageRow(t, contextWithDevices(nil), untagged, false)
	assertContains(t, row, `<span class="msg-meta">local0</span>`)
}

// The full text is never only in a title (T-2): the list opens the detail
// page, the live view expands the row (M-5).
func TestMessageRowFullTextWithoutHover(t *testing.T) {
	row := renderMessageRow(t, contextWithDevices(nil), rowMessage, false)
	if strings.Contains(row, `title="first line`) {
		t.Errorf("message text in a title: %s", row)
	}
	if strings.Contains(row, "data-expand") {
		t.Errorf("list row is expandable: %s", row)
	}
	assertContains(t, row, `<span class="message-text">first line ⏎ second line</span>`)

	row = renderMessageRow(t, contextWithDevices(nil), rowMessage, true)
	assertContains(t, row,
		`<button type="button" class="msg-toggle" aria-expanded="false" data-expand>`,
		`<span class="message-whole">first line`+"\n"+`second line</span>`,
		`<a class="msg-detail" href="/messages/9">Open details ›</a>`,
	)
}
