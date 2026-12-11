// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"strings"
	"testing"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
)

func TestFormatJSON(t *testing.T) {
	cases := []struct {
		name, text     string
		ok             bool
		prefix, pretty string
	}{
		{"whole object", `{"a":1,"b":[true,null]}`, true, "", "{\n  \"a\": 1,\n  \"b\": [\n    true,\n    null\n  ]\n}"},
		{"array", ` [1, 2] `, true, "", "[\n  1,\n  2\n]"},
		{"tasmota prefix", `MQT: tele/tasmota_9FBF00/SENSOR = {"Time":"2026-12-01T11:00:00","ENERGY":{"Power":12}}`, true,
			"MQT: tele/tasmota_9FBF00/SENSOR =", "{\n  \"Time\": \"2026-12-01T11:00:00\",\n  \"ENERGY\": {\n    \"Power\": 12\n  }\n}"},
		{"bracket in prefix", `[info] state = {"on":true}`, true, "[info] state =", "{\n  \"on\": true\n}"},
		{"key order kept", `{"z":1,"a":2}`, true, "", "{\n  \"z\": 1,\n  \"a\": 2\n}"},
		{"trailing newline", "x = {\"a\":1}\n", true, "x =", "{\n  \"a\": 1\n}"},
		{"invalid", `MQT: x = {"a":1`, false, "", ""},
		{"broken", `MQT: x = {"a":}`, false, "", ""},
		{"text after json", `x = {"a":1} done`, false, "", ""},
		{"empty object", `x = {}`, false, "", ""},
		{"plain", `WIF: link down`, false, "", ""},
		{"empty", ``, false, "", ""},
	}
	for _, tc := range cases {
		got, ok := formatJSON(tc.text)
		if ok != tc.ok || got.Prefix != tc.prefix || got.JSON != tc.pretty {
			t.Errorf("%s: formatJSON = %+v, %v; want prefix %q json %q, %v", tc.name, got, ok, tc.prefix, tc.pretty, tc.ok)
		}
	}

	long := "x = {\"a\":\"" + strings.Repeat("y", jsonFormatMax) + "\"}"
	if _, ok := formatJSON(long); ok {
		t.Error("text above jsonFormatMax was parsed")
	}
}

func TestDetailPageFormatsJSON(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))

	_, body := get(t, h, "/messages/3") // tasmota: MQT: tele/tasmota_9FBF00/STATE = {"POWER":"ON"}
	assertContains(t, body,
		`data-message-view="formatted" aria-pressed="true"`,
		`<pre class="message-full" tabindex="0" data-message-raw hidden>MQT: tele/tasmota_9FBF00/STATE = {&#34;POWER&#34;:&#34;ON&#34;}</pre>`,
		`<pre class="message-full message-prefix">MQT: tele/tasmota_9FBF00/STATE =</pre>`,
		"{\n  &#34;POWER&#34;: &#34;ON&#34;\n}</pre>",
	)

	_, body = get(t, h, "/messages/4") // WIF: link down
	if strings.Contains(body, "data-message-formatted") || strings.Contains(body, "data-message-view") {
		t.Error("message without JSON has a formatted view")
	}
	assertContains(t, body, `<pre class="message-full" tabindex="0" data-message-raw>WIF: link down</pre>`)
}

func TestDetailPageCopyButtons(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	_, body := get(t, h, "/messages/10?host=nas&range=all")
	// The permalink has no filter.
	assertContains(t, body, `data-copy="text"`, `data-copy="link" data-copy-url="/messages/10"`)
}

func TestDetailPageStepsWithinHostWithoutFilter(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))

	_, body := get(t, h, "/messages/9") // nas: 1, 8, 9, 10
	assertContains(t, body,
		`href="/messages/8" rel="prev" aria-keyshortcuts="ArrowLeft"`,
		`href="/messages/10" rel="next" aria-keyshortcuts="ArrowRight"`,
		"within nas",
	)
	if strings.Contains(body, "Back to the filtered list") {
		t.Error("permalink offers a way back to a list")
	}

	_, body = get(t, h, "/messages/10") // newest of nas
	assertContains(t, body, `href="/messages/9" rel="prev"`, `<span class="button secondary disabled" aria-disabled="true">Newer ›</span>`)
	if strings.Contains(body, `rel="next"`) {
		t.Error("newest message has a newer link")
	}
}

func TestDetailPageStepsWithinListFilter(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))

	// All messages: neighbours by id, any host.
	_, body := get(t, h, "/messages/10?range=all")
	assertContains(t, body,
		`href="/messages/9?range=all" rel="prev"`,
		`href="/messages/11?range=all" rel="next"`,
		"within the filtered list",
		`href="/messages?range=all">Back to the filtered list`,
	)

	// Another host than the message's: router 2, 6, 7, 13.
	_, body = get(t, h, "/messages/10?host=router&range=all&before=5")
	assertContains(t, body,
		`href="/messages/7?host=router&amp;range=all" rel="prev"`,
		`href="/messages/13?host=router&amp;range=all" rel="next"`,
	)

	// Last 24 h before fixtureNow excludes the messages of 30 November (ids 1, 2).
	_, body = get(t, h, "/messages/3?range=24h")
	assertContains(t, body, `href="/messages/4?range=24h" rel="next"`)
	if strings.Contains(body, `rel="prev"`) {
		t.Error("oldest message of the last 24 h has an older link")
	}
}

func TestDetailPageSimilarMessages(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))
	_, body := get(t, h, "/messages/3") // tasmota-9FBF00, tag tasmota: 3, 4, 14
	assertContains(t, body,
		`href="/messages?host=tasmota-9FBF00&amp;range=24h&amp;tag=tasmota">3 messages with tag tasmota in the last 24 h</a>`)

	_, body = get(t, h, "/messages/11") // 192.168.1.30, fallback without tag
	assertContains(t, body, `href="/messages?host=192.168.1.30&amp;range=24h">1 message in the last 24 h</a>`)
}

func TestRowsOpenTheDetailPage(t *testing.T) {
	h := newTestHandler(t, fixtureStore(t), service.New(""))

	// The list passes its filter on to the detail page.
	_, body := get(t, h, "/messages?host=nas&range=all")
	assertContains(t, body,
		`<tr data-id="10" data-href="/messages/10?host=nas&amp;range=all"`,
		`<td class="col-time"><a href="/messages/10?host=nas&amp;range=all" title="Show details">`,
		`<td class="col-host"><a href="/messages?host=nas&amp;range=all"`,
	)

	// The context table uses permalinks.
	_, body = get(t, h, "/messages/10?host=nas&range=all")
	assertContains(t, body, `<tr data-id="9" data-href="/messages/9"`, `<tr data-id="10" data-href="/messages/10" class="current">`)
}
