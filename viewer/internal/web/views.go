// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/noschvie/phylax-syslog-service/viewer/internal/devices"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/mqtt"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/service"
	"github.com/noschvie/phylax-syslog-service/viewer/internal/store"
)

// PageMeta are the values of the app shell.
type PageMeta struct {
	Title   string
	Nav     string // overview, messages, live, hosts, service; empty on the sign-in pages
	Version string
	// AssetVersion is appended to the URLs of the stylesheet and scripts.
	AssetVersion string
	TimeZone     string // "Europe/Vienna (CET)"
	ZoneAbbr     string // "CET"
	// AuthEnabled is false when no Keycloak is configured (notice in the top bar).
	AuthEnabled bool
	// Username and CSRFToken of the signed-in user, for the logout form.
	Username  string
	CSRFToken string
	// Authorized is true when the signed-in user has the required role.
	Authorized bool
	// Role is the line under the user's name in the user menu: the client
	// role that grants access, or "no access".
	Role string
	// Crumbs is the trail of a page below the top level (detail page); the
	// top-level pages have none (S-7).
	Crumbs []Crumb
	// FitViewport limits the page to the window height; only the list
	// scrolls (list pages: messages, live, hosts).
	FitViewport bool
}

// Crumb is one step of the breadcrumb trail; the last one has no Href.
type Crumb struct {
	Label string
	Href  string // viewer path; appURL adds the base path
}

// NavItem is one page of the top bar.
type NavItem struct {
	Key   string // PageMeta.Nav of the page
	Path  string
	Label string
}

// ShowNav reports whether the top bar lists the pages: not on the sign-in
// and access-denied pages, whose visitor cannot open them.
func (m PageMeta) ShowNav() bool {
	return !m.AuthEnabled || (m.Username != "" && m.Authorized)
}

// areaLabel is the title of the phone header: the area of the page, not its
// own title (the detail page belongs to Messages).
func areaLabel(nav string) string {
	for _, item := range navItems {
		if item.Key == nav {
			return item.Label
		}
	}
	return "Phylax Syslog"
}

// accountLabel names the avatar button of the phone header.
func accountLabel(meta PageMeta) string {
	if !meta.AuthEnabled {
		return "No sign-in"
	}
	return "Account: " + meta.Username
}

// initial is the letter of the avatar in the user menu.
func initial(name string) string {
	for _, r := range name {
		return strings.ToUpper(string(r))
	}
	return "?"
}

// Fitted returns the meta of a list page: the page keeps the window height
// and its table scrolls inside the panel.
func (m PageMeta) Fitted() PageMeta {
	m.FitViewport = true
	return m
}

// SignInView is the sign-in page.
type SignInView struct {
	Next  string
	Error string
}

// LoginURL starts the sign-in and returns to Next afterwards.
func (v SignInView) LoginURL() string {
	if v.Next == "" || v.Next == "/" {
		return "/auth/login"
	}
	return "/auth/login?" + url.Values{"next": {v.Next}}.Encode()
}

// ForbiddenView is the page for users without the client role.
type ForbiddenView struct {
	Username string
	Role     string
	ClientID string
}

const (
	pageSize      = 100
	errorSeverity = store.ErrorSeverity
	timeLayout    = "2006-01-02 15:04:05.000"
	// rowDateLayout and rowClockLayout split timeLayout for the message rows,
	// which leave the date out on phones (M-4a).
	rowDateLayout  = "2006-01-02"
	rowClockLayout = "15:04:05.000"
	dateLayout     = "2006-01-02 15:04"
	rfc3339Milli   = "2006-01-02T15:04:05.000Z07:00"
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

// ChecksLabel sums up the health checks: "6 of 7 passed".
func (s ServiceState) ChecksLabel() string {
	switch {
	case !s.Configured:
		return "Not configured"
	case !s.Reachable:
		return "Not available"
	case len(s.Checks) == 0:
		return "No checks"
	}
	passed := 0
	for _, check := range s.Checks {
		if check.Status == "ok" {
			passed++
		}
	}
	return fmt.Sprintf("%d of %d passed", passed, len(s.Checks))
}

// ChecksIndicator is the class of the worst health check.
func (s ServiceState) ChecksIndicator() string {
	if len(s.Checks) == 0 {
		return "muted"
	}
	worst := ""
	for _, check := range s.Checks {
		switch class := indicatorClass(check.Status); class {
		case "fail":
			return class
		case "degraded":
			worst = class
		}
	}
	return worst
}

// SymbolClass is the colour of the card symbol.
func (s ServiceState) SymbolClass() string { return symbolClass(s.IndicatorClass()) }

func symbolClass(indicator string) string {
	switch indicator {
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

// Detail is the text after the label in the status bar: the state, and the
// version while the service answers.
func (s ServiceState) Detail() string {
	if s.Reachable && s.Version != "" {
		return s.Label() + " · " + s.Version
	}
	return s.Label()
}

// StatusBarView is the live part of the status bar at the bottom of every
// page: the syslog service and the message database.
type StatusBarView struct {
	Service ServiceState
	// Database is empty when the database cannot be read.
	Database      store.Totals
	DatabaseError string
}

// DatabaseDetail is the text after the label of the database segment.
func (v StatusBarView) DatabaseDetail() string {
	if v.DatabaseError != "" {
		return "not available"
	}
	unit := " messages"
	if v.Database.Messages == 1 {
		unit = " message"
	}
	return formatBytes(v.Database.SizeBytes) + " · " + formatCount(v.Database.Messages) + unit
}

// DatabaseIndicator is the class of the status dot of the database segment.
func (v StatusBarView) DatabaseIndicator() string {
	if v.DatabaseError != "" {
		return "fail"
	}
	return ""
}

// ServiceView is the service page: status and health checks of the syslog
// service and the MQTT broker with the device names.
type ServiceView struct {
	Service ServiceState
	MQTT    MQTTState
}

// discoveryGrace is how long a new connection may have no devices before the
// tile warns: the retained messages arrive right after the subscription.
const discoveryGrace = 10 * time.Second

// MQTTState is the tile of the MQTT broker (#236). The zero value means that
// MQTT_BROKER is not set.
type MQTTState struct {
	Label     string
	Indicator string // class of the status dot
	Notes     []string
	Broker    string
	Since     string // "Connected since …"; empty while connecting
}

func newMQTTState(state mqtt.State, deviceCount int, now time.Time, location *time.Location) MQTTState {
	view := MQTTState{Broker: state.Broker}
	since := state.Since.In(location).Format(dateLayout)
	known := plural(int64(deviceCount), "device")
	switch state.Phase {
	case mqtt.Connecting:
		view.Label, view.Indicator = "Connecting", "muted"
		return view
	case mqtt.Disconnected:
		view.Label, view.Indicator = "Disconnected", "fail"
		if state.Error != "" {
			view.Notes = append(view.Notes, state.Error)
		}
		if deviceCount > 0 {
			view.Notes = append(view.Notes, known+" still known")
		}
		view.Since = "Disconnected since " + since
		return view
	}
	view.Since = "Connected since " + since
	switch {
	case state.SubscribeError != "":
		view.Label, view.Indicator = "Subscription failed", "degraded"
		view.Notes = []string{state.SubscribeError}
	case deviceCount == 0 && now.Sub(state.Since) > discoveryGrace:
		view.Label, view.Indicator = "No devices", "degraded"
		view.Notes = []string{"Check the read access to " + devices.DiscoveryFilter + " and SetOption19 0 on the devices"}
	default:
		view.Label = "Connected"
		view.Notes = []string{known}
	}
	return view
}

// Configured reports whether MQTT_BROKER is set.
func (s MQTTState) Configured() bool { return s.Label != "" }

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

// dailyDays is the number of days of the messages-per-day chart.
const dailyDays = 31

// DayBar is one local day of the messages-per-day chart, in SVG
// coordinates. The parts are stacked from the bottom: errors, warnings,
// the rest.
type DayBar struct {
	store.DayCount
	X, Width                float64
	ErrorY, ErrorHeight     float64
	WarningY, WarningHeight float64
	OtherY, OtherHeight     float64
	Label                   string // axis label, every 7th day ending today
	Date                    string // "Fri 4 Dec 2026"
	Title                   string // tooltip and accessible name
	// Link is the message list of the day; "" when the day has no messages
	// or the message retention has deleted them.
	Link       string
	CountsOnly bool
}

// Others is the number of messages that are neither errors nor warnings.
func (b DayBar) Others() int64 {
	return b.Total - b.Errors - b.Warnings
}

// DailyChart is the messages-per-day chart.
type DailyChart struct {
	Bars []DayBar
	Max  int64
	// HasNoData is true when some days lie before the start of the history.
	HasNoData   bool
	MarkerX     float64
	HasMarker   bool
	MarkerIndex int
}

// Rows are the days for the table below the chart, newest first.
func (c DailyChart) Rows() []DayBar {
	rows := slices.Clone(c.Bars)
	slices.Reverse(rows)
	return rows
}

// newDailyChart lays out the days; oldest is the oldest stored message,
// days that ended before it get no link to the message list.
func newDailyChart(days []store.DayCount, oldest time.Time) DailyChart {
	chart := DailyChart{}
	for _, day := range days {
		chart.Max = max(chart.Max, day.Total)
	}
	if len(days) == 0 {
		return chart
	}
	slot := float64(chartWidth) / float64(len(days))
	scale := 0.0
	if chart.Max > 0 {
		scale = (chartBaseline - chartTop) / float64(chart.Max)
	}
	height := func(count int64) float64 {
		if count <= 0 {
			return 0
		}
		return max(float64(count)*scale, 1)
	}
	for i, day := range days {
		bar := DayBar{
			DayCount:      day,
			X:             float64(i)*slot + 1,
			Width:         slot - 2,
			ErrorHeight:   height(day.Errors),
			WarningHeight: height(day.Warnings),
			Date:          dayLabel(day.Day),
		}
		bar.OtherHeight = height(bar.Others())
		bar.CountsOnly = !day.NoData && !oldest.IsZero() && !day.End().After(oldest)
		if !oldest.IsZero() && !oldest.Before(day.Day) && oldest.Before(day.End()) {
			chart.HasMarker = true
			chart.MarkerX = float64(i) * slot
			chart.MarkerIndex = i
		}
		bar.ErrorY = chartBaseline - bar.ErrorHeight
		bar.WarningY = bar.ErrorY - bar.WarningHeight
		bar.OtherY = bar.WarningY - bar.OtherHeight
		if (len(days)-1-i)%7 == 0 {
			bar.Label = day.Day.Format("2 Jan")
		}
		switch {
		case day.NoData:
			chart.HasNoData = true
			bar.Title = bar.Date + ": no data (before the start of the statistics)"
		default:
			bar.Title = fmt.Sprintf("%s: %s, %s, %s", bar.Date,
				plural(day.Total, "message"), plural(day.Errors, "error"), plural(day.Warnings, "warning"))
			if i == len(days)-1 {
				bar.Title += " (today so far)"
			}
			if bar.CountsOnly {
				bar.Title += " (counts only)"
			}
			if day.Total > 0 && !oldest.IsZero() && day.End().After(oldest) {
				bar.Link = dayLink(day.Day)
			}
		}
		chart.Bars = append(chart.Bars, bar)
	}
	return chart
}

// plural formats a count with its noun: "1 error", "1,204 errors".
func plural(n int64, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return formatCount(n) + " " + noun + "s"
}

// OverviewView is the overview page.
type OverviewView struct {
	Unavailable     string
	Overview        store.Overview
	Service         ServiceState
	Chart           Chart
	Daily           DailyChart
	DailyDays       int
	DBRetentionDays *int
	// DailyError is set when the messages per day could not be read.
	DailyError string
	// Updated is when the figures were read; the page refreshes itself.
	Updated  time.Time
	location *time.Location
}

// Subtitle is the subtitle of the overview with the time of the figures,
// e.g. "Service status and messages of the last 24 hours · updated 13:45".
func (v OverviewView) Subtitle() string {
	subtitle := "Service status and messages of the last 24 hours."
	if v.Updated.IsZero() {
		return subtitle
	}
	return strings.TrimSuffix(subtitle, ".") + " · updated " + v.Updated.In(v.location).Format("15:04")
}

// DatabaseAge is the number of local calendar days from the day of the
// oldest stored message up to and including today, with the database
// retention when the service reports one: "13 / 14 days since 2026-12-01".
func (v OverviewView) DatabaseAge() string {
	if v.Overview.Oldest.IsZero() {
		return "-"
	}
	oldest := v.Overview.Oldest.In(v.location)
	today := v.Updated.In(v.location)
	// UTC midnights represent calendar dates, avoiding DST-length days.
	start := time.Date(oldest.Year(), oldest.Month(), oldest.Day(), 0, 0, 0, 0, time.UTC)
	end := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	days := max(int(end.Sub(start)/(24*time.Hour))+1, 1)
	count := strconv.Itoa(days)
	if v.DBRetentionDays != nil && *v.DBRetentionDays > 0 {
		count += " / " + strconv.Itoa(*v.DBRetentionDays)
	}
	unit := " days"
	if days == 1 && (v.DBRetentionDays == nil || *v.DBRetentionDays <= 0) {
		unit = " day"
	}
	return count + unit + " since " + oldest.Format(dayLayout)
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

// dayLayout is a local day as range value and in the day links of the
// overview: range=2026-12-04.
const dayLayout = time.DateOnly

// parseDay reads a range value that names a local day and returns its start
// (local midnight); ok is false for every other value.
func parseDay(value string, location *time.Location) (time.Time, bool) {
	if location == nil {
		location = time.UTC
	}
	day, err := time.ParseInLocation(dayLayout, value, location)
	if err != nil {
		return time.Time{}, false
	}
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, location), true
}

// dayLabel is a day in links and summaries: "Fri 4 Dec 2026".
func dayLabel(day time.Time) string {
	return day.Format("Mon 2 Jan 2006")
}

// dayLink is the message list of one local day.
func dayLink(day time.Time) string {
	return "/messages?" + url.Values{"range": {day.Format(dayLayout)}}.Encode()
}

// parseMessagesQuery reads filter and cursor from the query string. Invalid
// values are ignored, so a hand-edited URL never fails. A range of the form
// 2026-12-04 is that day in location, with the same day boundaries as the
// messages per day on the overview.
func parseMessagesQuery(query url.Values, location *time.Location) (MessagesForm, store.Filter, store.Cursor) {
	form := MessagesForm{Range: defaultRange}
	filter := store.NoFilter()

	if value := query.Get("range"); value != "" {
		for _, option := range timeRanges {
			if option.Value == value {
				form.Range = value
			}
		}
		if day, ok := parseDay(value, location); ok {
			form.Range = value
			filter.From = day
			filter.Until = time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, location)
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

// DetailLink opens a message and passes the filter on, so Older / Newer on
// the detail page step within this list.
func (v MessagesView) DetailLink(id int64) string {
	return detailLink(id) + "?" + v.Form.values().Encode()
}

// RangeOptions are the choices of the time range field: the fixed ranges
// and, when the list shows one day (link from the overview), that day.
func (v MessagesView) RangeOptions() []rangeOption {
	if day, ok := parseDay(v.Form.Range, v.location); ok {
		return append(slices.Clone(timeRanges), rangeOption{Value: v.Form.Range, Label: dayLabel(day)})
	}
	return timeRanges
}

// rangeLabel describes the time range; "" for all messages.
func (v MessagesView) rangeLabel() string {
	for _, option := range v.RangeOptions() {
		if option.Value == v.Form.Range && option.Value != "all" {
			return option.Label
		}
	}
	return ""
}

// Subtitle describes the active filter.
func (v MessagesView) Subtitle() string {
	label := "All messages"
	if rangeLabel := v.rangeLabel(); rangeLabel != "" {
		label = rangeLabel
	}
	if v.Form.Host != "" {
		label += " from " + v.Form.Host
	}
	if v.Form.Tag != "" {
		label += ", " + tagFilterLabel(v.Form.Tag)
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

// FilterSummary is the one-line summary of the collapsed filter panel, e.g.
// "Last 24 hours · poysbrunn · warning or worse · 100 messages".
func (v MessagesView) FilterSummary() string {
	var parts []string
	if rangeLabel := v.rangeLabel(); rangeLabel != "" {
		parts = append(parts, rangeLabel)
	}
	parts = appendFilterParts(parts, v.Form.Host, v.Form.Severity)
	if facility, err := strconv.Atoi(v.Form.Facility); err == nil {
		parts = append(parts, facilityName(facility))
	}
	if v.Form.Tag != "" {
		parts = append(parts, tagFilterLabel(v.Form.Tag))
	}
	if v.Form.Text != "" {
		parts = append(parts, "“"+v.Form.Text+"”")
	}
	if len(parts) == 0 {
		parts = append(parts, "no filter")
	}
	if info := v.PageInfo(); info != "" && v.Error == "" {
		parts = append(parts, info)
	}
	return strings.Join(parts, " · ")
}

// KeepFilterOpen keeps the filter panel open on narrow screens when the
// query failed, so the filter can be corrected at once.
func (v MessagesView) KeepFilterOpen() bool {
	return v.Error != ""
}

// tagFilterLabel describes the tag filter: "tag mosquitto", or "no tag" for
// store.NoTag.
func tagFilterLabel(tag string) string {
	if tag == store.NoTag {
		return "no tag"
	}
	return "tag " + tag
}

// appendFilterParts adds host and severity to a filter summary.
func appendFilterParts(parts []string, host, severity string) []string {
	if host != "" {
		parts = append(parts, host)
	}
	if value, err := strconv.Atoi(severity); err == nil {
		parts = append(parts, severityName(value)+" or worse")
	}
	return parts
}

// recentHostLink opens the recent messages of a host.
func recentHostLink(host string) string {
	return "/messages?" + url.Values{"range": {"15m"}, "host": {host}}.Encode()
}

// tagMessagesLink is the message list of one host and tag (#183), store.NoTag
// for messages without tag. The time range is the shortest of the fixed
// ranges that still holds the tag's newest message, so a service that went
// silent opens with its last messages instead of an empty list.
func tagMessagesLink(host, tag string, lastSeen, now time.Time) string {
	if tag == "" {
		tag = store.NoTag
	}
	value := "all"
	for _, option := range timeRanges {
		if option.Duration > 0 && now.Sub(lastSeen) <= option.Duration {
			value = option.Value
			break
		}
	}
	return "/messages?" + url.Values{"range": {value}, "host": {host}, "tag": {tag}}.Encode()
}

// allOfHostLink is the message list of one host without time limit.
func allOfHostLink(host string) string {
	return "/messages?" + url.Values{"range": {"all"}, "host": {host}}.Encode()
}

func detailLink(id int64) string {
	return "/messages/" + strconv.FormatInt(id, 10)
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

// rowTextMax limits the message text in table rows: the message column of
// the list pages scrolls horizontally, and a single very long message would
// make the table many screens wide. The detail page shows the whole text.
const rowTextMax = 2000

// rowText is the message text of a table row: on one line, at most
// rowTextMax characters, cut with "…".
func rowText(text string) string {
	line := singleLine(text)
	if utf8.RuneCountInString(line) <= rowTextMax {
		return line
	}
	return string([]rune(line)[:rowTextMax]) + "…"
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

// --- Message detail ---------------------------------------------------------

// contextSize is the number of messages of the same host shown before and after.
const contextSize = 25

// similarWindow is the time range of the similar messages on the detail page.
const similarWindow = 24 * time.Hour

// listFilterParams are the query parameters of the message list that the
// detail page takes over (paging cursors excluded).
var listFilterParams = []string{"range", "host", "sev", "fac", "tag", "q"}

// hasListFilter reports whether the detail page was opened from the message
// list, which passes its filter in the query string.
func hasListFilter(query url.Values) bool {
	for _, name := range listFilterParams {
		if query.Has(name) {
			return true
		}
	}
	return false
}

// DetailView is the detail page of one message.
type DetailView struct {
	Unavailable string
	Message     store.Message
	Context     store.Context
	// JSON is the formatted JSON of the message text, if HasJSON.
	JSON    FormattedJSON
	HasJSON bool
	// ListQuery is the filter of the list the page was opened from (encoded
	// query string); "" for a permalink or the live view. Older and Newer
	// step within it, otherwise within the messages of the same host.
	ListQuery string
	// OlderID and NewerID are the neighbours; 0 if there is none.
	OlderID int64
	NewerID int64
	// Similar is the number of messages of the same host and tag within
	// similarWindow; -1 if it could not be counted.
	Similar  int64
	location *time.Location
}

// StepLink is the detail link of a neighbour, with the filter of the list.
func (v DetailView) StepLink(id int64) string {
	if v.ListQuery == "" {
		return detailLink(id)
	}
	return detailLink(id) + "?" + v.ListQuery
}

// StepScope describes what Older / Newer step through.
func (v DetailView) StepScope() string {
	if v.ListQuery != "" {
		return "within the filtered list"
	}
	return "within " + v.Message.Hostname
}

// ListLink is the list the page was opened from.
func (v DetailView) ListLink() string {
	return "/messages?" + v.ListQuery
}

// SimilarLink is the message list of the similar messages.
func (v DetailView) SimilarLink() string {
	values := url.Values{"range": {defaultRange}, "host": {v.Message.Hostname}}
	if v.Message.Tag != "" {
		values.Set("tag", v.Message.Tag)
	}
	return "/messages?" + values.Encode()
}

// SimilarText describes the similar messages, e.g. "3 messages with tag
// tasmota in the last 24 h".
func (v DetailView) SimilarText() string {
	count := "1 message"
	if v.Similar != 1 {
		count = formatCount(v.Similar) + " messages"
	}
	if v.Message.Tag == "" {
		return count + " in the last 24 h"
	}
	return count + " with tag " + v.Message.Tag + " in the last 24 h"
}

// FormatTime formats a time with milliseconds in the configured zone.
func (v DetailView) FormatTime(t time.Time) string {
	return t.In(v.location).Format(timeLayout)
}

// Delay describes how long after its own time stamp the message was received.
func (v DetailView) Delay() string {
	d := v.Message.ReceivedAt.Sub(v.Message.Timestamp)
	switch {
	case d == 0:
		return "same time"
	case d > 0:
		return "received " + formatDuration(d) + " after the message time"
	default:
		return "message time " + formatDuration(-d) + " after reception (sender clock ahead)"
	}
}

// FormatName is the readable name of the parser that read the message.
func (v DetailView) FormatName() string {
	switch v.Message.Format {
	case "rfc5424":
		return "RFC 5424"
	case "rfc3164":
		return "RFC 3164"
	case "phylax":
		return "Phylax ISO"
	case "fallback":
		return "Unparsed (raw text)"
	default:
		return v.Message.Format
	}
}

// Lines is the number of lines of the message text.
func (v DetailView) Lines() int {
	return strings.Count(v.Message.Text, "\n") + 1
}

// formatDuration formats a positive duration: 250 ms, 1.25 s, 3 min 4 s, 2 h 5 min, 3 days.
func formatDuration(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%d ms", d.Milliseconds())
	case d < time.Minute:
		return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.3f", d.Seconds()), "0"), ".") + " s"
	case d < time.Hour:
		return fmt.Sprintf("%d min %d s", int(d.Minutes()), int(d.Seconds())%60)
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h %d min", int(d.Hours()), int(d.Minutes())%60)
	default:
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	}
}

// --- Hosts ------------------------------------------------------------------

// HostRow is one row of the host list.
type HostRow struct {
	store.Host
	Quiet bool
	Ago   string
	// Tags are the services of the host from host_tags, most recently seen
	// first (#183). One tag is a label in the host cell; more than one get
	// sub-rows behind a disclosure button.
	Tags []HostTagRow
}

// HostTagRow is one tag of a host: a sub-row of the host list.
type HostTagRow struct {
	store.HostTag
	Quiet bool
	Ago   string
	Link  string
	// Extra marks the tags after the first maxVisibleTags, shown by "+n more".
	Extra bool
}

// maxVisibleTags is the number of tag sub-rows shown when a host is
// expanded; "+n more" reveals the rest.
const maxVisibleTags = 10

// Label is the tag as shown; messages without tag are "(no tag)".
func (t HostTagRow) Label() string {
	if t.Tag == "" {
		return "(no tag)"
	}
	return t.Tag
}

// HasTagRows reports whether the host gets a disclosure with sub-rows.
func (h HostRow) HasTagRows() bool { return len(h.Tags) > 1 }

// SingleTag is the label of the only tag of a host, "" otherwise.
func (h HostRow) SingleTag() string {
	if len(h.Tags) != 1 {
		return ""
	}
	return h.Tags[0].Label()
}

// MoreTags is the number of tags behind "+n more".
func (h HostRow) MoreTags() int { return max(len(h.Tags)-maxVisibleTags, 0) }

// TagRowID is the id of sub-row j of host i (aria-controls of the disclosure).
func TagRowID(i, j int) string { return fmt.Sprintf("host-%d-tag-%d", i, j) }

// TagRowIDs lists the ids of all sub-rows of host i.
func (h HostRow) TagRowIDs(i int) string {
	ids := make([]string, len(h.Tags))
	for j := range h.Tags {
		ids[j] = TagRowID(i, j)
	}
	return strings.Join(ids, " ")
}

// TagToggleLabel is the accessible name of the disclosure button.
func (h HostRow) TagToggleLabel() string {
	// starts with the visible text "3 tags" (WCAG 2.5.3 label in name)
	return fmt.Sprintf("%d tags of %s", len(h.Tags), h.Hostname)
}

// TagSummary is the phone line below a tag: "1,234 messages · 5 min ago".
func (t HostTagRow) TagSummary() string {
	word := "messages"
	if t.MessageCount == 1 {
		word = "message"
	}
	return formatCount(t.MessageCount) + " " + word + " · " + t.Ago
}

// HostsView is the host list.
type HostsView struct {
	Unavailable string
	Error       string
	Hosts       []HostRow
	QuietAfter  time.Duration
	// CanDelete shows the delete button and dialog (sign-in, service and
	// SERVICE_API_TOKEN configured).
	CanDelete bool
	location  *time.Location
}

func newHostsView(hosts []store.Host, now time.Time, quietAfter time.Duration, location *time.Location) HostsView {
	view := HostsView{QuietAfter: quietAfter, location: location}
	for _, h := range hosts {
		age := now.Sub(h.LastSeen)
		view.Hosts = append(view.Hosts, HostRow{Host: h, Quiet: age > quietAfter, Ago: formatAgo(age)})
	}
	return view
}

// withTags adds the tags of each host (store.HostTags); quiet uses the same
// HOST_QUIET_AFTER as the hosts.
func (v *HostsView) withTags(tags map[string][]store.HostTag, now time.Time) {
	for i := range v.Hosts {
		host := &v.Hosts[i]
		for j, tag := range tags[host.Hostname] {
			age := now.Sub(tag.LastSeen)
			host.Tags = append(host.Tags, HostTagRow{
				HostTag: tag,
				Quiet:   age > v.QuietAfter,
				Ago:     formatAgo(age),
				Link:    tagMessagesLink(host.Hostname, tag.Tag, tag.LastSeen, now),
				Extra:   j >= maxVisibleTags,
			})
		}
	}
}

// hostColumns is the number of columns of the hosts table.
func hostColumns(ctx context.Context, canDelete bool) int {
	n := 7
	if devicesEnabled(ctx) {
		n++
	}
	if canDelete {
		n++
	}
	return n
}

// tagAccessibleName names a tag in link labels: "tag mosquitto", "no tag".
func tagAccessibleName(tag HostTagRow) string {
	if tag.Tag == "" {
		return "no tag"
	}
	return "tag " + tag.Tag
}

// FormatDate formats a time to the minute in the configured zone.
func (v HostsView) FormatDate(t time.Time) string {
	return t.In(v.location).Format(dateLayout)
}

// QuietCount is the number of quiet hosts.
func (v HostsView) QuietCount() int {
	n := 0
	for _, h := range v.Hosts {
		if h.Quiet {
			n++
		}
	}
	return n
}

// Subtitle summarises the list.
func (v HostsView) Subtitle() string {
	switch quiet := v.QuietCount(); {
	case len(v.Hosts) == 0:
		return "Every sender that has sent a message, most recently seen first."
	case quiet == 0:
		return fmt.Sprintf("%d hosts, all sent a message within %s.", len(v.Hosts), formatQuietAfter(v.QuietAfter))
	default:
		return fmt.Sprintf("%d hosts, %d quiet for more than %s.", len(v.Hosts), quiet, formatQuietAfter(v.QuietAfter))
	}
}

// Sort keys of the host table (data-sort): the browser sorts the rows by
// these raw values instead of the displayed text ("5 min ago", "12,480").
// An empty key sorts last in both directions.

// sortMillis is a time as Unix milliseconds.
func sortMillis(t time.Time) string { return strconv.FormatInt(t.UnixMilli(), 10) }

// sortCount is a count without thousands separators.
func sortCount(n int64) string { return strconv.FormatInt(n, 10) }

// sortSeverity is the numeric severity (0 = emergency first in ascending
// order), empty if unknown.
func sortSeverity(severity int) string {
	if severity < 0 {
		return ""
	}
	return strconv.Itoa(severity)
}

// formatAgo formats the age of a time stamp: just now, 5 min ago, 3 h ago, 2 days ago.
func formatAgo(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	}
}

// formatQuietAfter formats HOST_QUIET_AFTER: 24h -> "24 h", 90m -> "90 min".
func formatQuietAfter(d time.Duration) string {
	if d%time.Hour == 0 {
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d min", int(d.Minutes()))
}

// --- Live view --------------------------------------------------------------

// liveMaxRows is the number of rows the live page keeps (viewer design 5.4).
const liveMaxRows = 100

// LiveForm holds the live filter as entered.
type LiveForm struct {
	Host     string
	Severity string
	Text     string
}

// parseLiveQuery reads the live filter; invalid values are ignored.
func parseLiveQuery(query url.Values) (LiveForm, string, int, string) {
	form := LiveForm{Host: strings.TrimSpace(query.Get("host")), Text: strings.TrimSpace(query.Get("q"))}
	severity := -1
	if value, err := strconv.Atoi(query.Get("sev")); err == nil && value >= 0 && value < len(store.SeverityNames) {
		severity = value
		form.Severity = strconv.Itoa(value)
	}
	return form, form.Host, severity, form.Text
}

func (f LiveForm) values() url.Values {
	values := url.Values{}
	for name, value := range map[string]string{"host": f.Host, "sev": f.Severity, "q": f.Text} {
		if value != "" {
			values.Set(name, value)
		}
	}
	return values
}

// LiveView is the live page.
type LiveView struct {
	Unavailable string
	Form        LiveForm
	Hosts       []string
	MaxRows     int
}

// StreamURL is the event source of the page.
func (v LiveView) StreamURL() string {
	if query := v.Form.values().Encode(); query != "" {
		return "/live/stream?" + query
	}
	return "/live/stream"
}

// Subtitle describes the active filter.
func (v LiveView) Subtitle() string {
	label := "New messages as they arrive"
	if v.Form.Host != "" {
		label += " from " + v.Form.Host
	}
	return label + fmt.Sprintf(", newest first; the page keeps the latest %d.", v.MaxRows)
}

// FilterSummary is the one-line summary of the collapsed filter panel. The
// number of messages is shown in the live bar, so it is not repeated here.
func (v LiveView) FilterSummary() string {
	parts := appendFilterParts(nil, v.Form.Host, v.Form.Severity)
	if v.Form.Text != "" {
		parts = append(parts, "“"+v.Form.Text+"”")
	}
	if len(parts) == 0 {
		return "no filter"
	}
	return strings.Join(parts, " · ")
}

func orDash(value string) string {
	if value == "" {
		return "–"
	}
	return value
}

func numberOrDash(value int) string {
	if value < 0 {
		return "–"
	}
	return strconv.Itoa(value)
}

func liveHostQuery(host string) string {
	return url.Values{"host": {host}}.Encode()
}
