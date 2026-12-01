// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package message parses syslog datagrams and formats log lines. It is a
// faithful port of the Node.js SyslogMessage (the reference implementation);
// test/contract/corpus holds its recorded results and corpus_test.go checks
// this package against them.
package message

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Datagram represents a raw UDP datagram received from a sender
type Datagram struct {
	Payload    []byte
	ReceivedAt time.Time
	RemoteAddr string // IP address of the sender
	RemotePort int
}

// Message represents a parsed syslog message
type Message struct {
	Priority       int
	Facility       int
	Level          int
	FacilityName   string
	LevelName      string
	Hostname       string
	Tag            string // "" when the message has no tag
	Content        string
	Timestamp      time.Time
	ParseError     bool
	ReceptionTime  time.Time
	SenderAddress  *string // nil when unknown
	Format         string  // rfc5424, rfc3164, phylax or fallback
	StructuredData *string // raw RFC 5424 STRUCTURED-DATA, nil if none
}

// Facility names (RFC 3164); other values are "UNKNOWN"
var facilityNames = map[int]string{
	0: "KERN", 1: "USER", 2: "MAIL", 3: "DAEMON", 4: "AUTH", 5: "SYSLOG", 6: "LPR", 7: "NEWS",
	8: "UUCP", 9: "CRON", 16: "LOCAL0", 17: "LOCAL1", 18: "LOCAL2", 19: "LOCAL3", 20: "LOCAL4",
	21: "LOCAL5", 22: "LOCAL6", 23: "LOCAL7",
}

var levelNames = map[int]string{
	0: "EMERG", 1: "ALERT", 2: "CRIT", 3: "ERR", 4: "WARNING", 5: "NOTICE", 6: "INFO", 7: "DEBUG",
}

func nameOr(names map[int]string, value int) string {
	if name, ok := names[value]; ok {
		return name
	}
	return "UNKNOWN"
}

// Fallback priority: USER.INFO
const fallbackPriority = 1*8 + 6

const (
	nilValue = "-"
	utf8BOM  = "\uFEFF"
)

// jsSpace is the character class of \s in JavaScript regular expressions,
// which unlike Go's \s also matches \v and Unicode spaces.
const jsSpace = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

// The patterns of the Node.js implementation. (?s): the message text may
// span several lines.
var (
	priorityPattern  = regexp.MustCompile(`^<(\d+)>`)
	tagPattern       = regexp.MustCompile(`(?s)^([^\[` + jsSpace + `:]+)(?:\[\d+\])?:[` + jsSpace + `]*(.*)$`)
	rfc3164Timestamp = regexp.MustCompile(`(?s)^(\w{3})[` + jsSpace + `]+(\d{1,2})[` + jsSpace + `]+(\d{2}):(\d{2}):(\d{2})[` + jsSpace + `]+(.+)`)
	hostnamePattern  = regexp.MustCompile(`(?s)^([^` + jsSpace + `]+)[` + jsSpace + `]+(.*)$`)
	iso8601Timestamp = regexp.MustCompile(`(?s)^(\d{4})-(\d{2})-(\d{2})[` + jsSpace + `]+(\d{2}):(\d{2}):(\d{2}),(\d{3})[` + jsSpace + `]+(.+)`)
	rfc5424Version   = regexp.MustCompile(`^[` + jsSpace + `]*\d{1,2} `)
	rfc5424Timestamp = regexp.MustCompile(`(?i)^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2})$`)
	jsSpaces         = regexp.MustCompile(`[` + jsSpace + `]+`)
	controlChars     = regexp.MustCompile(`[\x00-\x08\x0A-\x1F\x7F]`)
)

var months = map[string]time.Month{
	"Jan": 1, "Feb": 2, "Mar": 3, "Apr": 4, "May": 5, "Jun": 6,
	"Jul": 7, "Aug": 8, "Sep": 9, "Oct": 10, "Nov": 11, "Dec": 12,
}

// Parse parses a decoded datagram. sender is the IP address of the sender
// ("" if unknown); it becomes the hostname when the message has none.
// RFC 3164 and Phylax timestamps carry no zone and are read as local time.
func Parse(raw string, receptionTime time.Time, sender string) *Message {
	// Strip trailing line terminators; embedded ones are escaped when formatting
	raw = strings.TrimRight(raw, "\r\n\x00")

	msg := &Message{ReceptionTime: receptionTime}
	if sender != "" {
		s := sender
		msg.SenderAddress = &s
	}

	// Most specific format first, raw fallback last
	switch {
	case msg.parseRFC5424(raw):
		msg.Format = "rfc5424"
	case msg.parseRFC3164(raw):
		msg.Format = "rfc3164"
	case msg.parsePhylax(raw):
		msg.Format = "phylax"
	default:
		msg.parseFallback(raw)
	}
	return msg
}

func (m *Message) sender() string {
	if m.SenderAddress != nil {
		return *m.SenderAddress
	}
	return ""
}

// hostnameOr returns hostname, or the sender address, or "unknown".
func (m *Message) hostnameOr(hostname string) string {
	if hostname != "" {
		return hostname
	}
	if s := m.sender(); s != "" {
		return s
	}
	return "unknown"
}

func (m *Message) setPriority(priority int) {
	m.Priority = priority
	m.Facility = priority / 8
	m.Level = priority % 8
	m.FacilityName = nameOr(facilityNames, m.Facility)
	m.LevelName = nameOr(levelNames, m.Level)
}

// priority returns the <PRI> value and the rest of raw.
func priority(raw string) (int, string, bool) {
	match := priorityPattern.FindStringSubmatch(raw)
	if match == nil {
		return 0, "", false
	}
	value, err := strconv.Atoi(match[1])
	if err != nil {
		return 0, "", false
	}
	return value, raw[len(match[0]):], true
}

// setHostnameAndMessage splits "HOSTNAME [TAG:] MESSAGE" (RFC 3164 and Phylax).
func (m *Message) setHostnameAndMessage(remaining string) {
	match := hostnamePattern.FindStringSubmatch(remaining)
	if match == nil {
		firstWord := jsSpaces.Split(remaining, 2)[0]
		m.Hostname = m.hostnameOr(firstWord)
		m.Content = remaining
		return
	}
	m.Hostname = m.hostnameOr(match[1])
	if tag := tagPattern.FindStringSubmatch(match[2]); tag != nil {
		m.Tag = tag[1]
		m.Content = tag[2]
	} else {
		m.Tag = ""
		m.Content = match[2]
	}
}

// parseRFC3164: <PRI>Mmm dd hh:mm:ss HOSTNAME TAG: MSG (no year)
func (m *Message) parseRFC3164(raw string) bool {
	pri, rest, ok := priority(raw)
	if !ok {
		return false
	}
	m.setPriority(pri)

	match := rfc3164Timestamp.FindStringSubmatch(rest)
	if match == nil {
		return false
	}
	month, ok := months[match[1]]
	if !ok {
		return false
	}
	day, _ := strconv.Atoi(match[2])
	hour, _ := strconv.Atoi(match[3])
	minute, _ := strconv.Atoi(match[4])
	second, _ := strconv.Atoi(match[5])

	// RFC 3164 has no year: take the year that puts the time stamp closest
	// to the reception time. A sender clock running a few seconds ahead stays
	// in the current year; "Dec 31 23:59" received on 1 January belongs to
	// the previous year, "Jan 1 00:00" received on 31 December to the next.
	now := m.ReceptionTime
	year := now.In(time.Local).Year()
	var best time.Time
	for _, candidateYear := range []int{year - 1, year, year + 1} {
		candidate := time.Date(candidateYear, month, day, hour, minute, second, 0, time.Local)
		if best.IsZero() || absDuration(candidate.Sub(now)) < absDuration(best.Sub(now)) {
			best = candidate
		}
	}
	m.Timestamp = best

	m.setHostnameAndMessage(match[6])
	return true
}

func absDuration(d time.Duration) time.Duration {
	if d < 0 {
		return -d
	}
	return d
}

// parsePhylax: <PRI>YYYY-MM-DD HH:mm:ss,fff HOSTNAME TAG: MESSAGE (local time)
func (m *Message) parsePhylax(raw string) bool {
	pri, rest, ok := priority(raw)
	if !ok {
		return false
	}
	match := iso8601Timestamp.FindStringSubmatch(rest)
	if match == nil {
		return false
	}
	m.setPriority(pri)

	n := make([]int, 7)
	for i := range n {
		n[i], _ = strconv.Atoi(match[i+1])
	}
	m.Timestamp = time.Date(n[0], time.Month(n[1]), n[2], n[3], n[4], n[5], n[6]*int(time.Millisecond), time.Local)

	m.setHostnameAndMessage(match[8])
	return true
}

// reader reads space-separated tokens of an RFC 5424 header.
type reader struct {
	text string
	pos  int
}

func (r *reader) skipSpaces() {
	for r.pos < len(r.text) && r.text[r.pos] == ' ' {
		r.pos++
	}
}

func (r *reader) token() string {
	r.skipSpaces()
	start := r.pos
	for r.pos < len(r.text) && r.text[r.pos] != ' ' {
		r.pos++
	}
	return r.text[start:r.pos]
}

func (r *reader) at(pos int) byte {
	if pos < len(r.text) {
		return r.text[pos]
	}
	return 0
}

// parseRFC5424:
// <PRI>VERSION SP TIMESTAMP SP HOSTNAME SP APP-NAME SP PROCID SP MSGID SP STRUCTURED-DATA [SP MSG]
//
// "-" is the NILVALUE for every header field and for STRUCTURED-DATA.
// Lenient: a missing STRUCTURED-DATA field is accepted (the message follows
// MSGID directly).
func (m *Message) parseRFC5424(raw string) bool {
	pri, header, ok := priority(raw)
	if !ok {
		return false
	}
	version := rfc5424Version.FindString(header)
	if version == "" {
		return false
	}
	r := &reader{text: header, pos: len(version)}

	// TIMESTAMP: full RFC 3339 date-time with "Z" or a numeric offset, or "-"
	timestampToken := r.token()
	var timestamp time.Time
	if timestampToken == nilValue {
		timestamp = m.ReceptionTime
	} else {
		if !rfc5424Timestamp.MatchString(timestampToken) {
			return false
		}
		t, err := time.Parse(time.RFC3339Nano, strings.ToUpper(timestampToken))
		if err != nil {
			return false
		}
		// Millisecond precision, like a JavaScript Date
		timestamp = t.Truncate(time.Millisecond)
	}

	hostname := r.token()
	if hostname == "" {
		return false
	}
	appName := r.token()
	r.token() // PROCID
	r.token() // MSGID

	// STRUCTURED-DATA: "-" or one or more [SD-ID param="value" ...] elements.
	// Values may contain spaces and the escaped characters \" \\ \]
	var structuredData *string
	r.skipSpaces()
	if r.at(r.pos) == '-' && (r.pos+1 >= len(r.text) || r.text[r.pos+1] == ' ') {
		r.pos++
	} else if r.at(r.pos) == '[' {
		end := structuredDataEnd(r.text, r.pos)
		if end == -1 {
			return false
		}
		sd := r.text[r.pos:end]
		structuredData = &sd
		r.pos = end
	}

	// MSG: everything after the single separating space, unchanged
	if r.at(r.pos) == ' ' {
		r.pos++
	}
	content := r.text[min(r.pos, len(r.text)):]
	content = strings.TrimPrefix(content, utf8BOM)

	m.setPriority(pri)
	m.Timestamp = timestamp
	if hostname != nilValue {
		m.Hostname = hostname
	} else {
		m.Hostname = m.hostnameOr("")
	}
	if appName != "" && appName != nilValue {
		m.Tag = appName
	}
	m.StructuredData = structuredData
	m.Content = content
	return true
}

// structuredDataEnd returns the index after the last "]" of the
// STRUCTURED-DATA block starting at start (which must be "["), or -1 if the
// block is not terminated.
func structuredDataEnd(text string, start int) int {
	pos := start
	for pos < len(text) && text[pos] == '[' {
		pos++
		inValue := false
		for {
			if pos >= len(text) {
				return -1
			}
			c := text[pos]
			if inValue {
				if c == '\\' {
					pos += 2 // escaped character inside a quoted value
					continue
				}
				if c == '"' {
					inValue = false
				}
			} else if c == '"' {
				inValue = true
			} else if c == ']' {
				pos++
				break
			}
			pos++
		}
	}
	return pos
}

// parseFallback treats the entire datagram as the message.
func (m *Message) parseFallback(raw string) {
	m.Hostname = m.hostnameOr("")
	m.Content = raw
	m.Tag = ""
	m.Timestamp = m.ReceptionTime
	m.setPriority(fallbackPriority)
	m.StructuredData = nil
	m.ParseError = true
	m.Format = "fallback"
}

// formatLocalDateTime formats as YYYY-MM-DD HH:mm:ss.fff in local time.
func formatLocalDateTime(t time.Time) string {
	return t.In(time.Local).Format("2006-01-02 15:04:05.000")
}

// escapeControlChars escapes control characters so that every message stays
// on a single line, like rsyslog: "#" + 3-digit octal ("line1\nline2" ->
// "line1#012line2"). TAB is kept.
func escapeControlChars(s string) string {
	return controlChars.ReplaceAllStringFunc(s, func(c string) string {
		return fmt.Sprintf("#%03o", c[0])
	})
}

// joinFields joins the non-empty fields with single spaces.
func joinFields(fields ...string) string {
	kept := fields[:0]
	for _, f := range fields {
		if f != "" {
			kept = append(kept, f)
		}
	}
	return strings.Join(kept, " ")
}

func (m *Message) escapedTag() string {
	if m.Tag == "" {
		return ""
	}
	return "[" + escapeControlChars(m.Tag) + "]"
}

// FormatLine returns the log file line, always a single line:
//
//	standard: TIMESTAMP HOSTNAME [TAG] MESSAGE
//	extended: RECEPTION_TIME SENDER_ADDRESS TIMESTAMP HOSTNAME [TAG] MESSAGE
//
// Times are local time (TZ). Any other format value means standard.
func (m *Message) FormatLine(format string) string {
	hostname := escapeControlChars(m.Hostname)
	content := escapeControlChars(m.Content)
	if format == "extended" {
		sender := m.sender()
		if sender == "" {
			sender = "-"
		}
		return joinFields(formatLocalDateTime(m.ReceptionTime), sender,
			formatLocalDateTime(m.Timestamp), hostname, m.escapedTag(), content)
	}
	return joinFields(formatLocalDateTime(m.Timestamp), hostname, m.escapedTag(), content)
}

// DecodeUTF8 decodes a datagram like Node.js buffer.toString('utf-8'): every
// maximal invalid subsequence becomes one U+FFFD (WHATWG encoding standard).
func DecodeUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var sb strings.Builder
	sb.Grow(len(b) + 8)
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || size > 1 {
			sb.Write(b[i : i+size])
			i += size
			continue
		}
		sb.WriteRune(utf8.RuneError)
		i += invalidSequenceLength(b[i:])
	}
	return sb.String()
}

// invalidSequenceLength returns the length of the maximal subpart of an
// ill-formed sequence at the start of b (at least 1): a valid lead byte
// followed by as many valid continuation bytes as fit before the error.
func invalidSequenceLength(b []byte) int {
	lead := b[0]
	var need int
	lower, upper := byte(0x80), byte(0xBF)
	switch {
	case lead >= 0xC2 && lead <= 0xDF:
		need = 1
	case lead >= 0xE0 && lead <= 0xEF:
		need = 2
		if lead == 0xE0 {
			lower = 0xA0
		} else if lead == 0xED {
			upper = 0x9F
		}
	case lead >= 0xF0 && lead <= 0xF4:
		need = 3
		if lead == 0xF0 {
			lower = 0x90
		} else if lead == 0xF4 {
			upper = 0x8F
		}
	default:
		return 1
	}
	n := 1
	for n <= need && n < len(b) {
		c := b[n]
		if c < lower || c > upper {
			break
		}
		lower, upper = 0x80, 0xBF
		n++
	}
	return n
}
