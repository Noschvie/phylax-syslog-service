// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

// PageMeta are the values of the app shell.
type PageMeta struct {
	Title    string
	Nav      string // overview, messages
	Version  string
	TimeZone string // "Europe/Vienna (CET)"
	ZoneAbbr string // "CET"
}

const (
	pageSize      = 100
	errorSeverity = store.ErrorSeverity
	timeLayout    = "2006-01-02 15:04:05.000"
	dateLayout    = "2006-01-02 15:04"
	rfc3339Milli  = "2006-01-02T15:04:05.000Z07:00"
)

// --- Service status --------------------------------------------------------

// NamedCheck is one check of the service health report.
type NamedCheck struct {
	Name    string
	Status  string
	Message string
}

// ServiceState is what the overview knows about the syslog service.
type ServiceState struct {
	Configured bool
	Reachable  bool
	Status     string // ok, degraded, fail
	Version    string
	Error      string
	Checks     []NamedCheck
}

func newServiceState(configured bool, health service.Health, err error) ServiceState {
	state := ServiceState{Configured: configured}
	if !configured {
		return state
	}
	if err != nil {
		state.Error = err.Error()
		return state
	}
	state.Reachable = true
	state.Status = health.Status
	state.Version = health.Version
	for name, check := range health.Checks {
		state.Checks = append(state.Checks, NamedCheck{Name: name, Status: check.Status, Message: check.Message})
	}
	slices.SortFunc(state.Checks, func(a, b NamedCheck) int { return strings.Compare(a.Name, b.Name) })
	return state
}

// Label is the card value.
func (s ServiceState) Label() string {
	switch {
	case !s.Configured:
		return "Not configured"
	case !s.Reachable:
		return "Unreachable"
	case s.Status == "ok":
		return "Healthy"
	case s.Status == "degraded":
		return "Degraded"
	default:
		return "Failing"
	}
}

// Note is the line below the card value.
func (s ServiceState) Note() string {
	switch {
	case !s.Configured:
		return "Set SYSLOG_SERVICE_URL to show the service status"
	case !s.Reachable:
		return s.Error
	default:
		return "Version " + s.Version
	}
}

// IndicatorClass is the class of the status dot.
func (s ServiceState) IndicatorClass() string {
	switch {
	case !s.Configured:
		return "muted"
	case !s.Reachable:
		return "unknown"
	default:
		return indicatorClass(s.Status)
	}
}

// SymbolClass is the colour of the card symbol.
func (s ServiceState) SymbolClass() string {
	switch s.IndicatorClass() {
	case "":
		return "green"
	case "degraded":
		return "amber"
	case "muted":
		return "blue"
	default:
		return "red"
	}
}

func indicatorClass(status string) string {
	switch status {
	case "ok":
		return ""
	case "degraded":
		return "degraded"
	default:
		return "fail"
	}
}

// --- Overview --------------------------------------------------------------

const (
	chartWidth    = 480
	chartHeight   = 120
	chartBaseline = 119.0
	chartTop      = 4.0
)

// ChartBar is one hour of the bar chart, in SVG coordinates.
type ChartBar struct {
	X, Width, Height, ErrorHeight float64
	Label                         string
	Title                         string
}

// Chart is the messages-per-hour chart.
type Chart struct {
	Bars []ChartBar
	Max  int64
}

func newChart(buckets []store.HourBucket, location *time.Location) Chart {
	chart := Chart{}
	for _, bucket := range buckets {
		chart.Max = max(chart.Max, bucket.Count)
	}
	if len(buckets) == 0 {
		return chart
	}
	slot := float64(chartWidth) / float64(len(buckets))
	scale := 0.0
	if chart.Max > 0 {
		scale = (chartBaseline - chartTop) / float64(chart.Max)
	}
	for i, bucket := range buckets {
		start := bucket.Start.In(location)
		bar := ChartBar{
			X:           float64(i)*slot + 1,
			Width:       slot - 2,
			Height:      float64(bucket.Count) * scale,
			ErrorHeight: float64(bucket.Errors) * scale,
			Title: fmt.Sprintf("%s–%s: %s messages, %s errors or worse",
				start.Format("15:04"), start.Add(time.Hour).Format("15:04"),
				formatCount(bucket.Count), formatCount(bucket.Errors)),
		}
		if bucket.Count > 0 && bar.Height < 1 {
			bar.Height = 1
		}
		if start.Hour()%6 == 0 {
			bar.Label = start.Format("15:00")
		}
		chart.Bars = append(chart.Bars, bar)
	}
	return chart
}

// OverviewView is the overview page.
type OverviewView struct {
	Unavailable string
	Overview    store.Overview
	Service     ServiceState
	Chart       Chart
	location    *time.Location
}

// FormatDate formats a time as date and minute in the configured zone.
func (v OverviewView) FormatDate(t time.Time) string {
	if t.IsZero() {
		return "-"
	}
	return t.In(v.location).Format(dateLayout)
}

// --- Messages --------------------------------------------------------------

type rangeOption struct {
	Value    string
	Label    string
	Duration time.Duration
}

var timeRanges = []rangeOption{
	{"15m", "Last 15 minutes", 15 * time.Minute},
	{"1h", "Last hour", time.Hour},
	{"24h", "Last 24 hours", 24 * time.Hour},
	{"7d", "Last 7 days", 7 * 24 * time.Hour},
	{"all", "All", 0},
}

const defaultRange = "24h"

// MessagesForm holds the filter values as entered, for the form and links.
type MessagesForm struct {
	Range    string
	Host     string
	Severity string
	Facility string
	Tag      string
	Text     string
}

// parseMessagesQuery reads filter and cursor from the query string. Invalid
// values are ignored, so a hand-edited URL never fails.
func parseMessagesQuery(query url.Values) (MessagesForm, store.Filter, store.Cursor) {
	form := MessagesForm{Range: defaultRange}
	filter := store.NoFilter()

	if value := query.Get("range"); value != "" {
		for _, option := range timeRanges {
			if option.Value == value {
				form.Range = value
			}
		}
	}
	for _, option := range timeRanges {
		if option.Value == form.Range {
			filter.Since = option.Duration
		}
	}

	form.Host = strings.TrimSpace(query.Get("host"))
	filter.Host = form.Host

	if severity, err := strconv.Atoi(query.Get("sev")); err == nil && severity >= 0 && severity < len(store.SeverityNames) {
		form.Severity = strconv.Itoa(severity)
		filter.MaxSeverity = severity
	}
	if facility, err := strconv.Atoi(query.Get("fac")); err == nil && facility >= 0 && facility < len(store.FacilityNames) {
		form.Facility = strconv.Itoa(facility)
		filter.Facility = facility
	}

	form.Tag = strings.TrimSpace(query.Get("tag"))
	filter.Tag = form.Tag
	form.Text = strings.TrimSpace(query.Get("q"))
	filter.Text = form.Text

	var cursor store.Cursor
	if before, err := strconv.ParseInt(query.Get("before"), 10, 64); err == nil && before > 0 {
		cursor.Before = before
	} else if after, err := strconv.ParseInt(query.Get("after"), 10, 64); err == nil && after > 0 {
		cursor.After = after
	}
	return form, filter, cursor
}

// values returns the form as query parameters, without empty values.
func (f MessagesForm) values() url.Values {
	values := url.Values{}
	set := func(name, value string) {
		if value != "" {
			values.Set(name, value)
		}
	}
	set("range", f.Range)
	set("host", f.Host)
	set("sev", f.Severity)
	set("fac", f.Facility)
	set("tag", f.Tag)
	set("q", f.Text)
	return values
}

// MessagesView is the message list page.
type MessagesView struct {
	Unavailable string
	Error       string
	Form        MessagesForm
	Hosts       []string
	Page        store.Page
	location    *time.Location
}

func (v MessagesView) link(extra func(url.Values)) string {
	values := v.Form.values()
	if extra != nil {
		extra(values)
	}
	return "/messages?" + values.Encode()
}

// OlderLink continues after the oldest message of the page.
func (v MessagesView) OlderLink() string {
	last := v.Page.Messages[len(v.Page.Messages)-1].ID
	return v.link(func(values url.Values) { values.Set("before", strconv.FormatInt(last, 10)) })
}

// NewerLink goes back before the newest message of the page.
func (v MessagesView) NewerLink() string {
	if len(v.Page.Messages) == 0 {
		return v.link(nil)
	}
	first := v.Page.Messages[0].ID
	return v.link(func(values url.Values) { values.Set("after", strconv.FormatInt(first, 10)) })
}

// WithHost is the current filter restricted to one host.
func (v MessagesView) WithHost(host string) string {
	return v.link(func(values url.Values) { values.Set("host", host) })
}

// FormatTime formats a time with milliseconds in the configured zone.
func (v MessagesView) FormatTime(t time.Time) string {
	return t.In(v.location).Format(timeLayout)
}

// Subtitle describes the active filter.
func (v MessagesView) Subtitle() string {
	label := "All messages"
	for _, option := range timeRanges {
		if option.Value == v.Form.Range && option.Duration > 0 {
			label = option.Label
		}
	}
	if v.Form.Host != "" {
		label += " from " + v.Form.Host
	}
	return label + ", newest first."
}

// PageInfo is the text next to the paging buttons.
func (v MessagesView) PageInfo() string {
	switch n := len(v.Page.Messages); n {
	case 0:
		return ""
	case 1:
		return "1 message"
	default:
		return fmt.Sprintf("%s messages", formatCount(int64(n)))
	}
}

func hostLink(host string) string {
	return "/messages?" + url.Values{"range": {defaultRange}, "host": {host}}.Encode()
}

// --- Formatting -------------------------------------------------------------

func severityNames() []string { return store.SeverityNames }
func facilityNames() []string { return store.FacilityNames }
func severityName(severity int) string {
	return store.SeverityName(severity)
}
func facilityName(facility int) string {
	return store.FacilityName(facility)
}

// singleLine shows line breaks of a message as ⏎ in the one-line table cell.
func singleLine(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.NewReplacer("\n", " ⏎ ", "\r", " ⏎ ", "\t", " ").Replace(text)
}

// formatCount formats an integer with thousands separators: 12,480.
func formatCount(n int64) string {
	digits := strconv.FormatInt(n, 10)
	negative := strings.HasPrefix(digits, "-")
	digits = strings.TrimPrefix(digits, "-")
	var b strings.Builder
	for i, digit := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(digit)
	}
	if negative {
		return "-" + b.String()
	}
	return b.String()
}

// formatBytes formats a size: 734 KB, 12.4 MB, 1.2 GB.
func formatBytes(bytes int64) string {
	const unit = 1024
	switch {
	case bytes < unit*unit:
		return fmt.Sprintf("%d KB", (bytes+unit-1)/unit)
	case bytes < unit*unit*unit:
		return fmt.Sprintf("%.1f MB", float64(bytes)/(unit*unit))
	default:
		return fmt.Sprintf("%.1f GB", float64(bytes)/(unit*unit*unit))
	}
}

func fmtFloat(value float64) string {
	return strconv.FormatFloat(value, 'f', 1, 64)
}
