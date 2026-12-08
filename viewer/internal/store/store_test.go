// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests read the contract fixture written by the Node service
// (npm run fixture:db, service/internal/fixture): 14 messages received on
// 30 Nov 2026 10:00-10:01 UTC and 1 Dec 2026 10:00-10:11 UTC.

// fixtureNow lies shortly after the last fixture message.
var fixtureNow = time.Date(2026, 12, 1, 10, 30, 0, 0, time.UTC)

// FixturePath returns the fixture database: PHYLAX_FIXTURE_DB or build/fixture/syslog.db of the repository.
func fixturePath(t *testing.T) string {
	t.Helper()
	path := os.Getenv("PHYLAX_FIXTURE_DB")
	if path == "" {
		path = filepath.Join("..", "..", "..", "build", "fixture", "syslog.db")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("contract fixture %s missing: run `npm run fixture:db` in the repository root first (%v)", path, err)
	}
	return path
}

// openFixture copies the fixture into a temporary directory and opens it.
func openFixture(t *testing.T) *Store {
	t.Helper()
	data, err := os.ReadFile(fixturePath(t))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "syslog.db")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	s := New(path)
	t.Cleanup(func() { s.Close() })
	return s
}

func hostnames(messages []Message) []string {
	var names []string
	for _, m := range messages {
		names = append(names, m.Hostname)
	}
	return names
}

func TestCheckAcceptsFixture(t *testing.T) {
	if err := openFixture(t).Check(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestCheckReportsMissingAndForeignDatabases(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	err := New(filepath.Join(dir, "missing.db")).Check(ctx)
	if !IsUnavailable(err) || !strings.Contains(err.Error(), "SYSLOG_DB_ENABLED") {
		t.Errorf("missing database: got %v", err)
	}

	for name, pragmas := range map[string]string{
		"foreign": "PRAGMA application_id = 42",
		"newer":   "PRAGMA application_id = 1346915416; PRAGMA user_version = 99",
		"older":   "PRAGMA application_id = 1346915416; PRAGMA user_version = 4",
	} {
		path := filepath.Join(dir, name+".db")
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(pragmas + "; CREATE TABLE x (y)"); err != nil {
			t.Fatal(err)
		}
		db.Close()

		err = New(path).Check(ctx)
		if !IsUnavailable(err) {
			t.Errorf("%s database: got %v, want UnavailableError", name, err)
		}
	}
}

func TestStoreIsReadOnly(t *testing.T) {
	s := openFixture(t)
	db, err := s.conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("DELETE FROM messages"); err == nil {
		t.Fatal("DELETE succeeded on the read-only store")
	}
}

func TestMessagesNewestFirstAndAllFields(t *testing.T) {
	page, err := openFixture(t).Messages(context.Background(), NoFilter(), Cursor{}, 100, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 14 || page.HasOlder || page.HasNewer {
		t.Fatalf("got %d messages, older=%v newer=%v", len(page.Messages), page.HasOlder, page.HasNewer)
	}
	for i := 1; i < len(page.Messages); i++ {
		if page.Messages[i-1].ID <= page.Messages[i].ID {
			t.Fatal("messages are not ordered newest first")
		}
	}

	router := page.Messages[8] // received 10:03, RFC 5424 with structured data
	want := Message{
		ID:             6,
		ReceivedAt:     time.Date(2026, 12, 1, 10, 3, 0, 0, time.UTC),
		Timestamp:      time.Date(2026, 12, 1, 10, 3, 0, 3_000_000, time.UTC),
		Sender:         "192.168.1.5",
		Hostname:       "router",
		Facility:       20,
		Severity:       5,
		Tag:            "evntslog",
		Text:           "An application event log entry",
		Format:         "rfc5424",
		StructuredData: `[exampleSDID@32473 iut="3" eventSource="Application"]`,
	}
	if router != want {
		t.Errorf("message 6:\n got %+v\nwant %+v", router, want)
	}

	backup := page.Messages[4]
	if backup.Text != "Backup finished\nfiles: 1234\nsize: 5 GB" || backup.Format != "phylax" {
		t.Errorf("multi-line message: %+v", backup)
	}
	fallback := page.Messages[3]
	if fallback.Hostname != "192.168.1.30" || fallback.Tag != "" || fallback.Format != "fallback" {
		t.Errorf("fallback message: %+v", fallback)
	}
}

func TestMessagesFilters(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	query := func(f Filter) []Message {
		t.Helper()
		page, err := s.Messages(ctx, f, Cursor{}, 100, fixtureNow)
		if err != nil {
			t.Fatal(err)
		}
		return page.Messages
	}
	with := func(change func(*Filter)) Filter {
		f := NoFilter()
		change(&f)
		return f
	}

	if got := len(query(with(func(f *Filter) { f.Since = time.Hour }))); got != 12 {
		t.Errorf("last hour: %d messages, want 12", got)
	}
	if got := hostnames(query(with(func(f *Filter) { f.Host = "nas" }))); len(got) != 4 {
		t.Errorf("host nas: %v", got)
	}
	errors := query(with(func(f *Filter) { f.MaxSeverity = ErrorSeverity }))
	if got := hostnames(errors); !slices.Equal(got, []string{"router", "router", "tasmota-A1B2C3"}) {
		t.Errorf("errors: %v", got)
	}
	if got := len(query(with(func(f *Filter) { f.Facility = 16 }))); got != 4 {
		t.Errorf("facility local0: %d, want 4", got)
	}
	if got := len(query(with(func(f *Filter) { f.Tag = "tasmota" }))); got != 4 {
		t.Errorf("tag tasmota: %d, want 4", got)
	}
	combined := query(with(func(f *Filter) {
		f.Since = time.Hour
		f.Host = "router"
		f.MaxSeverity = 3
	}))
	if len(combined) != 2 {
		t.Errorf("combined filter: %v", hostnames(combined))
	}
}

func TestMessagesFullTextSearch(t *testing.T) {
	s := openFixture(t)
	search := func(text string) []string {
		t.Helper()
		f := NoFilter()
		f.Text = text
		page, err := s.Messages(context.Background(), f, Cursor{}, 100, fixtureNow)
		if err != nil {
			t.Fatalf("search %q: %v", text, err)
		}
		var texts []string
		for _, m := range page.Messages {
			texts = append(texts, m.Text)
		}
		return texts
	}

	if got := search("link"); !slices.Equal(got, []string{"WIF: link down"}) {
		t.Errorf("word: %v", got)
	}
	if got := search("perm"); len(got) != 1 || !strings.Contains(got[0], "Permission denied") {
		t.Errorf("prefix: %v", got)
	}
	if got := search("9FBF00 heap"); len(got) != 1 || !strings.Contains(got[0], "free heap") {
		t.Errorf("hostname and word: %v", got)
	}
	if got := search("GRÜSSE"); len(got) != 0 {
		// unicode61 folds case, but ß is not ss
		t.Errorf("unexpected match: %v", got)
	}
	if got := search("grüße"); len(got) != 1 {
		t.Errorf("umlaut: %v", got)
	}
	// FTS syntax from the user is neutralized instead of failing
	for _, input := range []string{`"`, `AND OR NOT`, `link"*`, `a:b`, `(x`, `-`} {
		f := NoFilter()
		f.Text = input
		if _, err := s.Messages(context.Background(), f, Cursor{}, 100, fixtureNow); err != nil {
			t.Errorf("search %q: %v", input, err)
		}
	}
}

func TestMatchQuery(t *testing.T) {
	for input, want := range map[string]string{
		"":                "",
		"   ":             "",
		"link":            `"link"*`,
		"9FBF link":       `"9FBF"* AND "link"*`,
		`say "hi"`:        `"say"* AND "hi"*`,
		`"`:               "",
		"tasmota-9FBF00":  `"tasmota-9FBF00"*`,
		" two\tspaces\n ": `"two"* AND "spaces"*`,
	} {
		if got := MatchQuery(input); got != want {
			t.Errorf("MatchQuery(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestMessagesKeysetPaging(t *testing.T) {
	s := openFixture(t)
	ctx := context.Background()
	f := NoFilter()

	first, err := s.Messages(ctx, f, Cursor{}, 5, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Messages) != 5 || !first.HasOlder || first.HasNewer {
		t.Fatalf("first page: %d older=%v newer=%v", len(first.Messages), first.HasOlder, first.HasNewer)
	}

	var ids []int64
	page := first
	for {
		for _, m := range page.Messages {
			ids = append(ids, m.ID)
		}
		if !page.HasOlder {
			break
		}
		last := page.Messages[len(page.Messages)-1].ID
		page, err = s.Messages(ctx, f, Cursor{Before: last}, 5, fixtureNow)
		if err != nil {
			t.Fatal(err)
		}
		if !page.HasNewer {
			t.Fatal("an older page must offer newer")
		}
	}
	if len(ids) != 14 || ids[0] != 14 || ids[13] != 1 {
		t.Errorf("paged ids: %v", ids)
	}

	// back to newer from the last page
	newer, err := s.Messages(ctx, f, Cursor{After: page.Messages[0].ID}, 5, fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	if got := []int64{newer.Messages[0].ID, newer.Messages[4].ID}; got[0] != 9 || got[1] != 5 {
		t.Errorf("newer page: first/last id %v, want [9 5]", got)
	}
	if !newer.HasNewer || !newer.HasOlder {
		t.Errorf("newer page flags: older=%v newer=%v", newer.HasOlder, newer.HasNewer)
	}
}

func TestHostnames(t *testing.T) {
	got, err := openFixture(t).Hostnames(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"192.168.1.30", "kitchen-display", "nas", "router", "tasmota-9FBF00", "tasmota-A1B2C3"}
	if !slices.Equal(got, want) {
		t.Errorf("hostnames = %v, want %v", got, want)
	}
}

func TestOverview(t *testing.T) {
	o, err := openFixture(t).Overview(context.Background(), fixtureNow)
	if err != nil {
		t.Fatal(err)
	}
	// 30 Nov 10:00/10:01 are more than 24 h before 1 Dec 10:30
	if o.Messages24h != 12 || o.Errors24h != 3 || o.TotalMessages != 14 {
		t.Errorf("counts: 24h=%d errors=%d total=%d", o.Messages24h, o.Errors24h, o.TotalMessages)
	}
	if o.TotalHosts != 6 || o.ActiveHosts24h != 6 {
		t.Errorf("hosts: total=%d active=%d", o.TotalHosts, o.ActiveHosts24h)
	}
	if !o.Oldest.Equal(time.Date(2026, 11, 30, 10, 0, 0, 0, time.UTC)) || !o.Newest.Equal(time.Date(2026, 12, 1, 10, 11, 0, 0, time.UTC)) {
		t.Errorf("oldest/newest: %s / %s", o.Oldest, o.Newest)
	}
	if len(o.Hourly) != 24 || !o.Hourly[23].Start.Equal(time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("hourly buckets: %d, last starts %s", len(o.Hourly), o.Hourly[23].Start)
	}
	if o.Hourly[23].Count != 12 || o.Hourly[23].Errors != 3 || o.Hourly[0].Count != 0 {
		t.Errorf("hourly counts: last=%+v first=%+v", o.Hourly[23], o.Hourly[0])
	}
	if len(o.TopHosts) != 5 || o.TopHosts[0].Count != 3 {
		t.Errorf("top hosts: %+v", o.TopHosts)
	}
	if o.SizeBytes <= 0 {
		t.Errorf("size: %d", o.SizeBytes)
	}
}

func TestTotals(t *testing.T) {
	totals, err := openFixture(t).Totals(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if totals.Messages != 14 || totals.SizeBytes <= 0 {
		t.Errorf("totals = %+v", totals)
	}
}
