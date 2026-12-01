// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package message

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Datagram represents a raw UDP datagram received from a sender
type Datagram struct {
	Payload    []byte
	ReceivedAt time.Time
	RemoteAddr string
	RemotePort int
}

// Message represents a parsed syslog message
type Message struct {
	Priority       int        `json:"priority"`
	Facility       int        `json:"facility"`
	Level          int        `json:"level"`
	FacilityName   string     `json:"facilityName"`
	LevelName      string     `json:"levelName"`
	Hostname       string     `json:"hostname"`
	Tag            string     `json:"tag"`
	Content        string     `json:"message"`
	Timestamp      time.Time  `json:"timestamp"`
	ParseError     bool       `json:"parseError"`
	ReceptionTime  time.Time  `json:"-"`
	SenderAddress  *string    `json:"senderAddress,omitempty"`
	Format         string     `json:"format"`
	StructuredData *string    `json:"structuredData,omitempty"`
}

// Facility names
var facilityNames = map[int]string{
	0:  "KERN",
	1:  "USER",
	2:  "MAIL",
	3:  "DAEMON",
	4:  "AUTH",
	5:  "SYSLOG",
	6:  "LPR",
	7:  "NEWS",
	8:  "UUCP",
	9:  "CRON",
	16: "LOCAL0",
	17: "LOCAL1",
	18: "LOCAL2",
	19: "LOCAL3",
	20: "LOCAL4",
	21: "LOCAL5",
	22: "LOCAL6",
	23: "LOCAL7",
}

// Level names
var levelNames = map[int]string{
	0: "EMERG",
	1: "ALERT",
	2: "CRIT",
	3: "ERR",
	4: "WARNING",
	5: "NOTICE",
	6: "INFO",
	7: "DEBUG",
}

// Regex patterns for parsing
var (
	priorityRe = regexp.MustCompile(`^<(\d+)>`)
	rfc3164Re  = regexp.MustCompile(`^(\w{3})\s+(\d{1,2})\s+(\d{2}):(\d{2}):(\d{2})\s+(.+)`)
	rfc5424Re  = regexp.MustCompile(`^1\s+(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.(\d+))?([Z+-].+?)\s+(\S+)\s+(\S+)\s+(\S+)\s+(\S+)\s+(.*)`)
	tagRe      = regexp.MustCompile(`^([^\[\s:]+)(?:\[\d+])?:\s*(.*)`)
)

// Parse parses a syslog message
// receptionTime is used for year inference and fallback
func Parse(raw string, receptionTime time.Time) *Message {
	msg := &Message{
		ReceptionTime: receptionTime,
		Timestamp:     receptionTime,
		ParseError:    false,
		Format:        "fallback",
	}

	// Remove trailing newlines and null bytes
	raw = strings.TrimRight(raw, "\n\r\x00")

	// Try to decode as UTF-8, replace invalid bytes
	raw = fixUTF8(raw)

	// Try RFC 5424 first
	if m := tryRFC5424(raw, msg, receptionTime); m != nil {
		m.ReceptionTime = receptionTime
		return m
	}

	// Try RFC 3164
	if m := tryRFC3164(raw, msg, receptionTime); m != nil {
		m.ReceptionTime = receptionTime
		return m
	}

	// Try Phylax ISO format
	if m := tryPhylaxISO(raw, msg, receptionTime); m != nil {
		m.ReceptionTime = receptionTime
		return m
	}

	// Fallback: treat entire message as content
	parsePriority(raw, msg)
	msg.Content = strings.TrimPrefix(raw, ">")
	msg.ParseError = true

	return msg
}

// extractSenderAddr extracts sender address from message (placeholder)
func extractSenderAddr(raw string) string {
	// In production, this would come from the UDP metadata
	// For now, return empty
	return ""
}

// fixUTF8 replaces invalid UTF-8 sequences with the Unicode replacement character
func fixUTF8(s string) string {
	// If the string is already valid UTF-8, return as-is
	if utf8.ValidString(s) {
		return s
	}

	// Convert to runes, which replaces invalid sequences
	runes := []rune(s)
	return string(runes)
}

// parsePriority extracts priority from <PRI> format
func parsePriority(raw string, msg *Message) {
	matches := priorityRe.FindStringSubmatch(raw)
	if len(matches) > 1 {
		var pri int
		if _, err := scanInt(matches[1], &pri); err == nil {
			msg.Priority = pri
			msg.Facility = pri / 8
			msg.Level = pri % 8
			msg.FacilityName = facilityNames[msg.Facility]
			msg.LevelName = levelNames[msg.Level]
		}
	}
}

// tryRFC5424 attempts to parse as RFC 5424 format
func tryRFC5424(raw string, msg *Message, receptionTime time.Time) *Message {
	// RFC 5424 format: <PRI>VERSION TIMESTAMP HOSTNAME TAG PROCID MSGID STRUCTDATA MSG
	// VERSION must be 1
	// TIMESTAMP is ISO 8601 with timezone

	if !strings.HasPrefix(raw, "<") {
		return nil
	}

	// Extract priority
	priEnd := strings.Index(raw, ">")
	if priEnd < 0 {
		return nil
	}

	parsePriority(raw, msg)

	// Rest of message should start with version
	rest := strings.TrimPrefix(raw[priEnd+1:], " ")
	if !strings.HasPrefix(rest, "1 ") {
		return nil
	}

	rest = strings.TrimPrefix(rest, "1 ")

	// Extract ISO timestamp
	// Format: 2026-12-01T12:00:00.123456+01:00
	spaceIdx := strings.Index(rest, " ")
	if spaceIdx < 0 {
		return nil
	}

	timeStr := rest[:spaceIdx]
	if !strings.Contains(timeStr, "T") {
		return nil
	}

	// Parse ISO 8601 timestamp
	ts, err := time.Parse(time.RFC3339Nano, timeStr)
	if err != nil {
		return nil
	}

	msg.Timestamp = ts

	// Extract hostname
	rest = rest[spaceIdx+1:]
	spaceIdx = strings.Index(rest, " ")
	if spaceIdx < 0 {
		return nil
	}

	msg.Hostname = rest[:spaceIdx]
	if msg.Hostname == "-" {
		msg.Hostname = ""
	}

	rest = rest[spaceIdx+1:]

	// Extract tag/appname
	spaceIdx = strings.Index(rest, " ")
	if spaceIdx < 0 {
		return nil
	}

	tag := rest[:spaceIdx]
	if tag != "-" {
		msg.Tag = tag
	}

	// Skip PROCID and MSGID
	rest = rest[spaceIdx+1:]
	spaceIdx = strings.Index(rest, " ")
	if spaceIdx < 0 {
		return nil
	}

	rest = rest[spaceIdx+1:]
	spaceIdx = strings.Index(rest, " ")
	if spaceIdx < 0 {
		return nil
	}

	rest = rest[spaceIdx+1:]

	// Skip structured data (if present)
	if strings.HasPrefix(rest, "[") {
		closeBracket := strings.Index(rest, "] ")
		if closeBracket > 0 {
			rest = rest[closeBracket+2:]
		} else {
			// No space after ], try newline
			closeBracket = strings.Index(rest, "]")
			if closeBracket > 0 {
				rest = rest[closeBracket+1:]
			}
		}
	}

	// Handle NILVALUE (-)
	if rest == "-" {
		msg.Content = ""
		msg.Format = "rfc5424"
		return msg
	}

	msg.Content = strings.TrimSpace(rest)
	msg.Format = "rfc5424"
	return msg
}

// tryRFC3164 attempts to parse as RFC 3164 format
func tryRFC3164(raw string, msg *Message, receptionTime time.Time) *Message {
	// RFC 3164 format: <PRI>MMM DD HH:MM:SS HOSTNAME TAG: MSG
	// or: <PRI>MMM DD HH:MM:SS HOSTNAME MSG

	parsePriority(raw, msg)

	// Remove priority part
	priEnd := strings.Index(raw, ">")
	if priEnd < 0 {
		return nil
	}

	rest := raw[priEnd+1:]

	// Try to match timestamp pattern
	matches := rfc3164Re.FindStringSubmatch(rest)
	if len(matches) < 7 {
		return nil
	}

	month, day, hour, minute, second := matches[1], matches[2], matches[3], matches[4], matches[5]
	hostnameAndRest := matches[6]

	// Parse month
	monthNum := parseMonth(month)
	if monthNum == 0 {
		return nil
	}

	var d, h, m, s int
	if _, err := scanInt(day, &d); err != nil {
		return nil
	}
	if _, err := scanInt(hour, &h); err != nil {
		return nil
	}
	if _, err := scanInt(minute, &m); err != nil {
		return nil
	}
	if _, err := scanInt(second, &s); err != nil {
		return nil
	}

	// Infer year (closest to reception time)
	year := inferYear(monthNum, d, h, m, s, receptionTime)

	// Parse timestamp
	msgTime := time.Date(year, time.Month(monthNum), d, h, m, s, 0, receptionTime.Location())
	msg.Timestamp = msgTime

	// Extract hostname and message
	spaceIdx := strings.Index(hostnameAndRest, " ")
	if spaceIdx < 0 {
		// No space means just hostname, no tag/message
		msg.Hostname = hostnameAndRest
		msg.Content = ""
		return msg
	}

	msg.Hostname = hostnameAndRest[:spaceIdx]
	rest = hostnameAndRest[spaceIdx+1:]

	// Try to extract tag
	if tagMatches := tagRe.FindStringSubmatch(rest); len(tagMatches) > 1 {
		msg.Tag = tagMatches[1]
		msg.Content = tagMatches[2]
	} else {
		msg.Content = rest
	}

	msg.Format = "rfc3164"
	return msg
}

// tryPhylaxISO attempts to parse Phylax ISO format
func tryPhylaxISO(raw string, msg *Message, receptionTime time.Time) *Message {
	// Phylax ISO format: [SENDER_IP] YYYY-MM-DD HH:mm:ss,fff MESSAGE
	// Example: [192.0.2.1] 2026-12-01 12:00:00,123 message text

	if !strings.HasPrefix(raw, "[") {
		return nil
	}

	closeIdx := strings.Index(raw, "] ")
	if closeIdx < 0 {
		return nil
	}

	// Skip sender IP for now
	rest := raw[closeIdx+2:]

	// Look for ISO timestamp pattern
	parts := strings.SplitN(rest, " ", 4)
	if len(parts) < 3 {
		return nil
	}

	dateStr := parts[0]
	timeStr := parts[1]

	if !strings.Contains(dateStr, "-") || !strings.Contains(timeStr, ":") {
		return nil
	}

	// Try to parse as YYYY-MM-DD HH:mm:ss,fff
	timeStr = strings.ReplaceAll(timeStr, ",", ".")
	fullTime := dateStr + "T" + timeStr
	ts, err := time.Parse("2006-01-02T15:04:05.000", fullTime)
	if err != nil {
		return nil
	}

	msg.Timestamp = ts
	msg.Hostname = ""

	if len(parts) >= 4 {
		msg.Content = strings.Join(parts[3:], " ")
	}

	msg.Format = "phylax"
	return msg
}

// inferYear infers the year for RFC 3164 messages (which don't include year)
// Uses the year that puts the timestamp closest to the reception time
func inferYear(month, day, hour, minute, second int, receptionTime time.Time) int {
	now := receptionTime
	currentYear := now.Year()

	// Try current year, previous year, and next year
	candidates := []int{currentYear - 1, currentYear, currentYear + 1}

	var bestYear int
	var bestDiff time.Duration = 1<<63 - 1 // Max int64

	for _, year := range candidates {
		candidate := time.Date(year, time.Month(month), day, hour, minute, second, 0, receptionTime.Location())
		diff := candidate.Sub(now)
		if diff < 0 {
			diff = -diff
		}

		if diff < bestDiff {
			bestDiff = diff
			bestYear = year
		}
	}

	return bestYear
}

// Helper functions

func parseMonth(monthStr string) int {
	months := map[string]int{
		"Jan": 1, "Feb": 2, "Mar": 3, "Apr": 4, "May": 5, "Jun": 6,
		"Jul": 7, "Aug": 8, "Sep": 9, "Oct": 10, "Nov": 11, "Dec": 12,
	}
	if m, ok := months[monthStr]; ok {
		return m
	}
	return 0
}

func scanInt(s string, v *int) (int, error) {
	for i, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid digit at position %d", i)
		}
	}
	var result int
	for _, c := range s {
		result = result*10 + int(c-'0')
	}
	*v = result
	return result, nil
}

// escapeControlChars escapes control characters in syslog format (rsyslog style)
// Line breaks stay as \n, tabs stay as-is
func escapeControlChars(s string) string {
	result := make([]byte, 0, len(s)*2)
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 || b == 0x7f {
			switch b {
			case '\n', '\t':
				result = append(result, b)
			default:
				// Octal escape: #012 for newline, etc.
				result = append(result, '#')
				result = append(result, '0'+b/64%8)
				result = append(result, '0'+b/8%8)
				result = append(result, '0'+b%8)
			}
		} else {
			result = append(result, b)
		}
	}
	return string(result)
}

// FormatOutput formats the message as an output line
func (m *Message) FormatOutput(format string) string {
	if format != "standard" && format != "extended" {
		format = "standard"
	}

	// Format timestamp as YYYY-MM-DD HH:mm:ss.fff
	year := m.Timestamp.Year()
	month := int(m.Timestamp.Month())
	day := m.Timestamp.Day()
	hour := m.Timestamp.Hour()
	minute := m.Timestamp.Minute()
	second := m.Timestamp.Second()
	millis := m.Timestamp.Nanosecond() / 1_000_000

	timestamp := sprintf("%04d-%02d-%02d %02d:%02d:%02d.%03d",
		year, month, day, hour, minute, second, millis)

	hostname := m.Hostname
	if hostname == "" {
		hostname = "unknown"
	}

	var tag string
	if m.Tag != "" {
		tag = "[" + m.Tag + "]"
	}

	content := escapeControlChars(m.Content)

	if format == "extended" {
		pri := sprintf("%03d", m.Priority)
		fac := sprintf("%02d", m.Facility)
		lev := sprintf("%d", m.Level)
		return sprintf("%s %s %s %s %s%s %s", timestamp, pri, fac, lev, hostname, tag, content)
	}

	return sprintf("%s %s%s %s", timestamp, hostname, tag, content)
}

// Helper sprintf-like function
func sprintf(format string, args ...interface{}) string {
	return fmt.Sprintf(format, args...)
}
