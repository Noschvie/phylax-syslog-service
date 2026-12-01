// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package live

import (
	"strings"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

// Filter is the filter of one live view: host, minimum severity and text.
// It is applied in memory to every new message, so the database is queried
// once for all browsers.
type Filter struct {
	Host        string
	MaxSeverity int // -1 = all
	words       []string
}

// NewFilter returns a filter. Every word of text must occur in the message,
// tag or hostname (case-insensitive, anywhere in the text).
func NewFilter(host string, maxSeverity int, text string) Filter {
	return Filter{Host: host, MaxSeverity: maxSeverity, words: strings.Fields(strings.ToLower(text))}
}

// Match reports whether m passes the filter.
func (f Filter) Match(m store.Message) bool {
	if f.Host != "" && m.Hostname != f.Host {
		return false
	}
	if f.MaxSeverity >= 0 && (m.Severity < 0 || m.Severity > f.MaxSeverity) {
		return false
	}
	if len(f.words) == 0 {
		return true
	}
	haystack := strings.ToLower(m.Text + "\x00" + m.Tag + "\x00" + m.Hostname)
	for _, word := range f.words {
		if !strings.Contains(haystack, word) {
			return false
		}
	}
	return true
}
