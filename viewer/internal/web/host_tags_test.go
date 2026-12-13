// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

// Hosts page with the tags of the fixture (#183): nas has four tags, router
// four, tasmota-9FBF00 one, 192.168.1.30 only messages without tag.
func TestHostsPageShowsTags(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	_, body := get(t, h, "/hosts")

	// one tag: a label, no disclosure
	assertContains(t, body,
		`tasmota-9FBF00</a> <span class="tag-label">tasmota</span>`,
		`192.168.1.30</a> <span class="tag-label">(no tag)</span>`,
	)
	if strings.Contains(body, `data-tag-toggle="tasmota-9FBF00"`) {
		t.Error("a host with one tag must not get a disclosure")
	}

	// more tags: a closed disclosure that names the rows it controls
	nas := hostGroup(t, body, "nas")
	assertContains(t, nas,
		`<button type="button" class="tag-toggle" aria-expanded="false" aria-controls="`,
		`" aria-label="4 tags of nas" data-tag-toggle="nas">`,
		`<span aria-hidden="true">4 tags</span>`,
	)
	controls := regexp.MustCompile(`aria-controls="([^"]*)"`).FindStringSubmatch(nas)
	rows := regexp.MustCompile(`<tr id="([^"]*)" class="tag-row[^"]*" data-tag-row hidden>`).FindAllStringSubmatch(nas, -1)
	var ids []string
	for _, row := range rows {
		ids = append(ids, row[1])
	}
	if controls == nil || len(ids) != 4 || controls[1] != strings.Join(ids, " ") {
		t.Errorf("aria-controls %v, hidden tag rows %v", controls, ids)
	}
	// most recently seen first; the link's range holds the newest message:
	// backup 10:07 (23 min before fixtureNow) -> 1h, cron on 30 Nov -> 7d
	order := []string{">backup</a>", ">systemd</a>", ">smartd</a>", ">cron</a>"}
	last := -1
	for _, tag := range order {
		i := strings.Index(nas, tag)
		if i < last {
			t.Errorf("tag rows of nas not ordered by last seen: %s", tag)
		}
		last = i
	}
	assertContains(t, nas,
		`href="/messages?host=nas&amp;range=1h&amp;tag=backup" aria-label="Messages of nas with tag backup">backup</a>`,
		`href="/messages?host=nas&amp;range=7d&amp;tag=cron"`,
		// the tag of 30 Nov is quiet, the host is not
		`class="tag-row quiet" data-tag-row hidden><td class="col-host"><a class="tag-link" href="/messages?host=nas&amp;range=7d&amp;tag=cron"`,
		`<span class="cell-sub tag-phone-meta">1 message · 24 h ago</span>`,
	)
	if strings.Contains(nas, "data-tag-more") {
		t.Error("four tags need no +n more")
	}
}

// hostGroup returns the tbody of one host.
func hostGroup(t *testing.T, body, host string) string {
	t.Helper()
	start := strings.Index(body, fmt.Sprintf(`<tbody class="host-group" data-hostname="%s">`, host))
	if start < 0 {
		t.Fatalf("no tbody for %s", host)
	}
	end := strings.Index(body[start:], "</tbody>")
	return body[start : start+end]
}

func TestHostsPageShowsTenTagsAndMore(t *testing.T) {
	path := fixtureCopy(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 9; i++ {
		if _, err := db.Exec(`INSERT INTO host_tags (hostname, tag, first_seen, last_seen, message_count) VALUES ('nas', ?, 0, ?, 1)`,
			fmt.Sprintf("extra-%d", i), int64(1000+i)); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s := store.New(path)
	t.Cleanup(func() { s.Close() })

	h := newTestHandler(t, s, service.New(""))
	_, body := get(t, h, "/hosts")
	nas := hostGroup(t, body, "nas")
	if n := strings.Count(nas, "data-tag-extra"); n != 3 {
		t.Errorf("tag rows behind +n more = %d, want 3 (13 tags, 10 shown)", n)
	}
	// the oldest tags are the extra ones; the more row spans all 7 columns
	assertContains(t, nas,
		`aria-label="13 tags of nas"`,
		`<tr class="tag-row tag-more-row" data-tag-row data-tag-more-row hidden><td colspan="7"><button type="button" class="tag-more" data-tag-more>+3 more</button>`,
		`data-tag-row data-tag-extra hidden><td class="col-host"><a class="tag-link" href="/messages?host=nas&amp;range=all&amp;tag=extra-0"`,
	)
}

func TestTagMessagesLink(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		tag      string
		lastSeen time.Time
		want     string
	}{
		{"mosquitto", now.Add(-time.Minute), "/messages?host=h&range=15m&tag=mosquitto"},
		{"mosquitto", now.Add(-15 * time.Minute), "/messages?host=h&range=15m&tag=mosquitto"},
		{"mosquitto", now.Add(-16 * time.Minute), "/messages?host=h&range=1h&tag=mosquitto"},
		{"a b", now.Add(-5 * time.Hour), "/messages?host=h&range=24h&tag=a+b"},
		{"", now.Add(-3 * 24 * time.Hour), "/messages?host=h&range=7d&tag=-"},
		{"old", now.Add(-8 * 24 * time.Hour), "/messages?host=h&range=all&tag=old"},
	}
	for _, c := range cases {
		if got := tagMessagesLink("h", c.tag, c.lastSeen, now); got != c.want {
			t.Errorf("%q %v: %s, want %s", c.tag, now.Sub(c.lastSeen), got, c.want)
		}
	}
}

func TestMessagesPageTagFilter(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))

	_, body := get(t, h, "/messages?host=nas&range=7d&tag=cron")
	assertContains(t, body, "Last 7 days from nas, tag cron, newest first.", `name="tag" value="cron"`)
	if strings.Contains(body, "Backup finished") {
		t.Error("tag filter shows another tag")
	}

	// messages without tag
	_, body = get(t, h, "/messages?range=all&tag=-")
	assertContains(t, body, "All messages, no tag, newest first.", " · no tag · 1 message")

	// a tag that went silent answers with an empty list, not an error
	_, body = get(t, h, "/messages?host=nas&range=15m&tag=cron")
	if strings.Contains(body, "Query failed") {
		t.Error("silent tag: query failed")
	}
}
