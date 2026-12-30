// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Message is one row of the messages table.
type Message struct {
	ID             int64
	ReceivedAt     time.Time
	Timestamp      time.Time
	Sender         string
	Hostname       string
	Facility       int
	Severity       int
	Tag            string
	Text           string
	Format         string
	StructuredData string
}

// Filter selects messages. Zero values mean "no restriction"; MaxSeverity and
// Facility use -1 for that, because 0 is a valid value.
type Filter struct {
	// Since limits to messages received within this duration before now; 0 = all.
	Since time.Duration
	// From and Until limit to messages received in [From, Until); zero = open.
	From, Until time.Time
	// Host is an exact hostname.
	Host string
	// MaxSeverity keeps messages with severity <= MaxSeverity (0 emergency .. 7 debug).
	MaxSeverity int
	// Facility is an exact facility number.
	Facility int
	// Tag is an exact tag; NoTag selects messages without tag.
	Tag string
	// Text is a full-text search: every word is searched as a prefix, all must match.
	Text string
}

// NoTag as Filter.Tag (and as the tag query parameter) selects messages
// without tag. RFC 5424 uses "-" as its nil value, and the parser never
// stores it as a tag of an RFC 5424 message.
const NoTag = "-"

// NoFilter returns a filter without restrictions.
func NoFilter() Filter {
	return Filter{MaxSeverity: -1, Facility: -1}
}

// Cursor positions a page by message id (keyset paging).
type Cursor struct {
	// Before returns the page of messages older than this id.
	Before int64
	// After returns the page of messages newer than this id.
	After int64
}

// Page is one page of messages, newest first.
type Page struct {
	Messages []Message
	HasOlder bool
	HasNewer bool
}

// selectMessages selects all columns in the order scanMessages expects.
const selectMessages = `SELECT id, received_at, timestamp, coalesce(sender, ''), hostname,
	       coalesce(facility, -1), coalesce(severity, -1), coalesce(tag, ''),
	       message, format, coalesce(structured_data, '')
	FROM messages`

// scanMessages reads and closes rows of selectMessages.
func scanMessages(rows *sql.Rows) ([]Message, error) {
	defer rows.Close()
	var messages []Message
	for rows.Next() {
		var m Message
		var receivedAt, timestamp int64
		if err := rows.Scan(&m.ID, &receivedAt, &timestamp, &m.Sender, &m.Hostname, &m.Facility,
			&m.Severity, &m.Tag, &m.Text, &m.Format, &m.StructuredData); err != nil {
			return nil, err
		}
		m.ReceivedAt = time.UnixMilli(receivedAt).UTC()
		m.Timestamp = time.UnixMilli(timestamp).UTC()
		messages = append(messages, m)
	}
	return messages, rows.Err()
}

// MatchQuery turns user input into an FTS5 query: every word is quoted (no
// FTS syntax from the browser) and searched as a prefix; all words must match.
// "9FBF link" becomes `"9FBF"* AND "link"*`. Returns "" if no word remains.
func MatchQuery(text string) string {
	var terms []string
	for _, word := range strings.Fields(text) {
		word = strings.ReplaceAll(word, `"`, "")
		if word == "" {
			continue
		}
		terms = append(terms, `"`+word+`"*`)
	}
	return strings.Join(terms, " AND ")
}

// indexThreshold is the largest estimated number of matching messages for
// which Messages reads the matches through an index and sorts them by id.
// Above it, sorting the matches takes too long; they are usually dense enough
// that walking the table by id finds a page after a few rows (see walkRows).
const indexThreshold = 20000

// walkRows is the number of ids Messages walks at most to find a page before
// it leaves the choice of the plan to SQLite.
const walkRows = 20000

// Messages returns one page of messages matching the filter, newest first.
//
// For a host or severity filter Messages estimates the number of matches from
// message_stats_hourly and, if it is small, reads them through the index of
// that column (see messageIndex). Otherwise it walks the table by id from the
// start of the page, over at most walkRows ids. That finds the page after a
// few rows while matches are dense; SQLite left alone would read all matches
// of a chatty host through the index and sort them. The limit matters when
// matches are rare at that point (a host that went silent, the last page of
// the range, a rare tag): SQLite does not know that id and received_at grow
// together, so the walk would read the rest of the table. If the walk does
// not fill the page, SQLite chooses the plan.
func (s *Store) Messages(ctx context.Context, filter Filter, cursor Cursor, limit int, now time.Time) (Page, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return Page{}, err
	}
	index := s.messageIndex(ctx, db, filter, now)
	query, args, order := messagesQuery(filter, cursor, limit, now, index)
	var messages []Message
	if !s.tagOutOfRange(ctx, db, filter, now) {
		if index == "" && walkable(filter, cursor, now) {
			walk, walkArgs := walkQuery(filter, cursor, limit, now)
			if messages, err = queryMessages(ctx, db, walk, walkArgs); err != nil {
				return Page{}, err
			}
		}
		// A full walk is the page: no row nearer to its start was left out.
		if len(messages) <= limit {
			if messages, err = queryMessages(ctx, db, query, args); err != nil {
				return Page{}, err
			}
		}
	}

	page := Page{}
	more := len(messages) > limit
	if more {
		messages = messages[:limit]
	}
	if order == "ASC" {
		for i, j := 0, len(messages)-1; i < j; i, j = i+1, j-1 {
			messages[i], messages[j] = messages[j], messages[i]
		}
		page.HasNewer = more
		page.HasOlder = true // we came from an older page
	} else {
		page.HasOlder = more
		page.HasNewer = cursor.Before > 0 // we came from a newer page
	}
	page.Messages = messages
	return page, nil
}

// queryMessages runs a query of messagesQuery or walkQuery.
func queryMessages(ctx context.Context, db *sql.DB, query string, args []any) ([]Message, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}

// walkable reports whether walking by id can find the page: not for a
// full-text search, which has its own index, and not for the first page of a
// range that ended in the past, where the walk would start after the range.
func walkable(filter Filter, cursor Cursor, now time.Time) bool {
	if MatchQuery(filter.Text) != "" {
		return false
	}
	return cursor != (Cursor{}) || filter.Until.IsZero() || filter.Until.After(now)
}

// walkQuery is messagesQuery limited to the walkRows ids next to the start of
// the page. NOT INDEXED leaves SQLite only the order by id.
func walkQuery(filter Filter, cursor Cursor, limit int, now time.Time) (query string, args []any) {
	where, args, order := messagesWhere(filter, cursor, now)
	switch {
	case cursor.After > 0:
		where = append(where, "id <= ?")
		args = append(args, cursor.After+walkRows)
	case cursor.Before > 0:
		where = append(where, "id >= ?")
		args = append(args, cursor.Before-walkRows)
	default:
		where = append(where, "id > (SELECT max(id) FROM messages) - ?")
		args = append(args, walkRows)
	}
	return selectMessages + " NOT INDEXED WHERE " + strings.Join(where, " AND ") +
		" ORDER BY id " + order + " LIMIT ?", append(args, limit+1)
}

// messagesWhere returns the conditions of filter and cursor with their
// arguments; order is "DESC" or "ASC" (paging towards newer messages).
func messagesWhere(filter Filter, cursor Cursor, now time.Time) (where []string, args []any, order string) {
	if lower := lowerBound(filter, now); lower > 0 {
		where = append(where, "received_at >= ?")
		args = append(args, lower)
	}
	if !filter.Until.IsZero() {
		where = append(where, "received_at < ?")
		args = append(args, filter.Until.UnixMilli())
	}
	if filter.Host != "" {
		where = append(where, "hostname = ?")
		args = append(args, filter.Host)
	}
	if filter.MaxSeverity >= 0 {
		where = append(where, "severity <= ?")
		args = append(args, filter.MaxSeverity)
	}
	if filter.Facility >= 0 {
		where = append(where, "facility = ?")
		args = append(args, filter.Facility)
	}
	switch filter.Tag {
	case "":
	case NoTag:
		where = append(where, "coalesce(tag, '') = ''")
	default:
		where = append(where, "tag = ?")
		args = append(args, filter.Tag)
	}
	if match := MatchQuery(filter.Text); match != "" {
		where = append(where, "id IN (SELECT rowid FROM messages_fts WHERE messages_fts MATCH ?)")
		args = append(args, match)
	}

	order = "DESC"
	switch {
	case cursor.After > 0:
		where = append(where, "id > ?")
		args = append(args, cursor.After)
		order = "ASC"
	case cursor.Before > 0:
		where = append(where, "id < ?")
		args = append(args, cursor.Before)
	}
	return where, args, order
}

// messagesQuery builds the query of Messages. index names the index that
// selects the matches; with "" SQLite chooses the plan.
func messagesQuery(filter Filter, cursor Cursor, limit int, now time.Time, index string) (query string, args []any, order string) {
	where, args, order := messagesWhere(filter, cursor, now)
	conditions := ""
	if len(where) > 0 {
		conditions = " WHERE " + strings.Join(where, " AND ")
	}
	// One more row than requested shows whether there is a further page.
	limitClause := fmt.Sprintf(" ORDER BY id %s LIMIT ?", order)
	args = append(args, limit+1)
	if index == "" {
		return selectMessages + conditions + limitClause, args, order
	}
	// The subquery finds the ids of the page in the index (sorting only the
	// matching ids); the outer query reads just these rows.
	return selectMessages + " WHERE id IN (SELECT id FROM messages INDEXED BY " + index +
		conditions + limitClause + ") ORDER BY id " + order, args, order
}

// tagOutOfRange reports whether host_tags shows that no message matches the
// tag (and host) of the filter within its time range: the tag is unknown,
// its newest message is older than the range or its oldest one is not
// before the range's end. Messages then returns an empty page without
// reading the messages table, which would otherwise walk the whole table for
// a tag that went silent (a tag has no index). On an error it reports false.
func (s *Store) tagOutOfRange(ctx context.Context, db *sql.DB, filter Filter, now time.Time) bool {
	if filter.Tag == "" {
		return false
	}
	tag := filter.Tag
	if tag == NoTag {
		tag = ""
	}
	query := `SELECT min(first_seen), max(last_seen) FROM host_tags WHERE tag = ?`
	args := []any{tag}
	if filter.Host != "" {
		query += " AND hostname = ?"
		args = append(args, filter.Host)
	}
	var first, last sql.NullInt64
	if err := db.QueryRowContext(ctx, query, args...).Scan(&first, &last); err != nil {
		return false
	}
	if !last.Valid {
		return true
	}
	if lower := lowerBound(filter, now); lower > 0 && last.Int64 < lower {
		return true
	}
	return !filter.Until.IsZero() && first.Int64 >= filter.Until.UnixMilli()
}

// lowerBound returns the start of the time range in Unix milliseconds, 0 if open.
func lowerBound(filter Filter, now time.Time) int64 {
	var lower int64
	if filter.Since > 0 {
		lower = now.Add(-filter.Since).UnixMilli()
	}
	if !filter.From.IsZero() && filter.From.UnixMilli() > lower {
		lower = filter.From.UnixMilli()
	}
	return lower
}

// messageIndex returns the index Messages reads the matches through, or ""
// for the walk by id. It chooses an index only for a host or
// severity filter without full-text search, and only if message_stats_hourly
// counts at most indexThreshold matches in the time range. The count is an
// estimate: it covers whole hours and ignores facility and tag.
func (s *Store) messageIndex(ctx context.Context, db *sql.DB, filter Filter, now time.Time) string {
	if MatchQuery(filter.Text) != "" || (filter.Host == "" && filter.MaxSeverity < 0) {
		return ""
	}
	const hourMs = int64(time.Hour / time.Millisecond)
	var where []string
	var args []any
	if lower := lowerBound(filter, now); lower > 0 {
		where = append(where, "bucket >= ?")
		args = append(args, lower-lower%hourMs)
	}
	if !filter.Until.IsZero() {
		where = append(where, "bucket < ?")
		args = append(args, filter.Until.UnixMilli())
	}
	if filter.Host != "" {
		where = append(where, "hostname = ?")
		args = append(args, filter.Host)
	}
	if filter.MaxSeverity >= 0 {
		// -1 counts messages without severity, which severity <= ? never matches.
		where = append(where, "severity BETWEEN 0 AND ?")
		args = append(args, filter.MaxSeverity)
	}
	var estimate int64
	if err := db.QueryRowContext(ctx,
		"SELECT coalesce(sum(count), 0) FROM message_stats_hourly WHERE "+strings.Join(where, " AND "),
		args...).Scan(&estimate); err != nil {
		// Without an estimate the page is still correct, only slower.
		return ""
	}
	if estimate > indexThreshold {
		return ""
	}
	if filter.Host != "" {
		return "messages_hostname_received_at_severity"
	}
	return "messages_severity_received_at"
}

// Hostnames returns all known hostnames, sorted.
func (s *Store) Hostnames(ctx context.Context) ([]string, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return nil, err
	}
	return queryStrings(ctx, db, "SELECT hostname FROM hosts ORDER BY hostname COLLATE NOCASE")
}

// HourBucket is the number of messages received in one hour.
type HourBucket struct {
	Start  time.Time
	Count  int64
	Errors int64
}

// HostCount is the number of messages of one host.
type HostCount struct {
	Hostname string
	Count    int64
	Errors   int64
}

// Overview are the key figures of the overview page.
type Overview struct {
	Messages24h    int64
	Errors24h      int64
	ActiveHosts24h int64
	TotalHosts     int64
	TotalMessages  int64
	Oldest         time.Time // zero if the database is empty
	Newest         time.Time
	Hourly         []HourBucket // 24 buckets, the last one is the current hour
	TopHosts       []HostCount  // most messages in the last 24 h
	SizeBytes      int64
}

// ErrorSeverity is the highest severity counted as error (0 emergency .. 3 error).
const ErrorSeverity = 3

// Overview returns the key figures relative to now.
//
// The counts come from message_stats_hourly (hourly counts per host and
// severity, kept by triggers of the service), so that the overview does not
// read the messages of the last 24 h. Only the started hour at the start of
// the 24 h window is counted from the messages.
func (s *Store) Overview(ctx context.Context, now time.Time) (Overview, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return Overview{}, err
	}
	const hourMs = int64(time.Hour / time.Millisecond)
	since := now.Add(-24 * time.Hour).UnixMilli()
	edge := since - since%hourMs // first full hour of the window
	if edge < since {
		edge += hourMs
	}
	o := Overview{SizeBytes: s.SizeBytes()}

	// counts per host and severity in the last 24 h
	rows, err := db.QueryContext(ctx,
		`SELECT hostname, severity, sum(c) FROM (
		   SELECT hostname, severity, count AS c FROM message_stats_hourly WHERE bucket >= ?
		   UNION ALL
		   SELECT hostname, coalesce(severity, -1), count(*) FROM messages
		    WHERE received_at >= ? AND received_at < ? GROUP BY 1, 2
		 ) GROUP BY hostname, severity`,
		edge, since, edge)
	if err != nil {
		return Overview{}, err
	}
	perHost := map[string]*HostCount{}
	for rows.Next() {
		var hostname string
		var severity, count int64
		if err := rows.Scan(&hostname, &severity, &count); err != nil {
			rows.Close()
			return Overview{}, err
		}
		h := perHost[hostname]
		if h == nil {
			h = &HostCount{Hostname: hostname}
			perHost[hostname] = h
		}
		h.Count += count
		o.Messages24h += count
		if isError(severity) {
			h.Errors += count
			o.Errors24h += count
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Overview{}, err
	}
	for _, h := range perHost {
		o.TopHosts = append(o.TopHosts, *h)
	}
	sort.Slice(o.TopHosts, func(i, j int) bool {
		a, b := o.TopHosts[i], o.TopHosts[j]
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Hostname < b.Hostname
	})
	if len(o.TopHosts) > 5 {
		o.TopHosts = o.TopHosts[:5]
	}

	if err := db.QueryRowContext(ctx,
		`SELECT count(*), coalesce(sum(last_seen >= ?), 0) FROM hosts`, since).
		Scan(&o.TotalHosts, &o.ActiveHosts24h); err != nil {
		return Overview{}, err
	}

	// separate subqueries: min and max each read one index entry
	var oldest, newest sql.NullInt64
	if err := db.QueryRowContext(ctx,
		`SELECT (SELECT coalesce(sum(count), 0) FROM message_stats_hourly),
		        (SELECT min(received_at) FROM messages),
		        (SELECT max(received_at) FROM messages)`).
		Scan(&o.TotalMessages, &oldest, &newest); err != nil {
		return Overview{}, err
	}
	if oldest.Valid {
		o.Oldest = time.UnixMilli(oldest.Int64).UTC()
		o.Newest = time.UnixMilli(newest.Int64).UTC()
	}

	// 24 hourly buckets ending with the current hour
	first := now.UTC().Truncate(time.Hour).Add(-23 * time.Hour)
	o.Hourly = make([]HourBucket, 24)
	for i := range o.Hourly {
		o.Hourly[i].Start = first.Add(time.Duration(i) * time.Hour)
	}
	rows, err = db.QueryContext(ctx,
		`SELECT (bucket - ?) / 3600000, sum(count),
		        sum(CASE WHEN severity BETWEEN 0 AND ? THEN count ELSE 0 END)
		 FROM message_stats_hourly WHERE bucket >= ? GROUP BY bucket`,
		first.UnixMilli(), ErrorSeverity, first.UnixMilli())
	if err != nil {
		return Overview{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var bucket, count, errorCount int64
		if err := rows.Scan(&bucket, &count, &errorCount); err != nil {
			return Overview{}, err
		}
		if bucket >= 0 && bucket < int64(len(o.Hourly)) {
			o.Hourly[bucket].Count = count
			o.Hourly[bucket].Errors = errorCount
		}
	}
	return o, rows.Err()
}

// isError reports whether severity counts as error; -1 stands for none.
func isError(severity int64) bool {
	return severity >= 0 && severity <= ErrorSeverity
}

func queryStrings(ctx context.Context, db *sql.DB, query string, args ...any) ([]string, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var values []string
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return nil, err
		}
		values = append(values, value)
	}
	return values, rows.Err()
}

// Totals is the size of the database and the number of stored messages, for
// the status bar of every page.
type Totals struct {
	Messages  int64
	SizeBytes int64
}

// Totals reads the number of messages from message_stats_hourly, so it does
// not count the messages table.
func (s *Store) Totals(ctx context.Context) (Totals, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return Totals{}, err
	}
	t := Totals{SizeBytes: s.SizeBytes()}
	if err := db.QueryRowContext(ctx,
		`SELECT coalesce(sum(count), 0) FROM message_stats_hourly`).Scan(&t.Messages); err != nil {
		return Totals{}, err
	}
	return t, nil
}
