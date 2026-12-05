// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bytes"
	"encoding/json"
	"strings"
)

// FormattedJSON is a message text that is, or ends with, a JSON object or
// array, e.g. `MQT: tele/tasmota_9FBF00/SENSOR = {"Time":…}` from Tasmota.
type FormattedJSON struct {
	// Prefix is the text before the JSON, trimmed; "" if the whole text is JSON.
	Prefix string
	// JSON is the JSON indented by two spaces, keys in their original order.
	JSON string
}

const (
	// jsonFormatMax limits the text that is parsed; longer texts stay raw.
	jsonFormatMax = 64 << 10
	// jsonCandidates is the number of "{" and "[" tried as start of the JSON.
	jsonCandidates = 16
)

// formatJSON finds a JSON object or array at the end of text and indents it.
// The earliest "{" or "[" from which the rest of the text is valid JSON is the
// start, so nested objects stay inside. It reports false if there is no such
// JSON, if it is invalid, or if indenting would not change anything ({} or []).
func formatJSON(text string) (FormattedJSON, bool) {
	trimmed := strings.TrimRight(text, " \t\r\n")
	if trimmed == "" || len(trimmed) > jsonFormatMax {
		return FormattedJSON{}, false
	}
	if last := trimmed[len(trimmed)-1]; last != '}' && last != ']' {
		return FormattedJSON{}, false
	}
	tried := 0
	for i := 0; i < len(trimmed) && tried < jsonCandidates; i++ {
		if trimmed[i] != '{' && trimmed[i] != '[' {
			continue
		}
		tried++
		candidate := []byte(trimmed[i:])
		if !json.Valid(candidate) {
			continue
		}
		var b bytes.Buffer
		if err := json.Indent(&b, candidate, "", "  "); err != nil {
			continue
		}
		if !bytes.ContainsRune(b.Bytes(), '\n') {
			return FormattedJSON{}, false
		}
		return FormattedJSON{Prefix: strings.TrimSpace(trimmed[:i]), JSON: b.String()}, true
	}
	return FormattedJSON{}, false
}
