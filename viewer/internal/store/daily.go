// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"time"
)

// WarningSeverity is the severity counted as warning.
const WarningSeverity = 4

// HourCount is the number of messages of one hour bucket of
// message_stats_history, by severity class.
type HourCount struct {
	Start    time.Time
	Total    int64
	Errors   int64 // severity 0-3
	Warnings int64 // severity 4
}

// DayCount is the number of messages received on one local day.
type DayCount struct {
	// Day is the local midnight that starts the day.
	Day      time.Time
	Total    int64
	Errors   int64 // severity 0-3
	Warnings int64 // severity 4
	// NoData marks a day that ended before message_stats_history starts:
	// its count is unknown, not 0.
	NoData bool
}

// End is the local midnight that ends the day (23, 24 or 25 hours later).
func (d DayCount) End() time.Time {
	return nextDay(d.Day)
}

// DailyCounts returns the messages per local day of the last days days in
// location; the last day is today so far. The counts come from
// message_stats_history, which keeps them independent of the message
// retention. Days before the start of the history are marked NoData.
func (s *Store) DailyCounts(ctx context.Context, now time.Time, location *time.Location, days int) ([]DayCount, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return nil, err
	}
	local := now.In(location)
	first := time.Date(local.Year(), local.Month(), local.Day()-(days-1), 0, 0, 0, 0, location)

	// min reads the first entry of the primary key
	var start sql.NullInt64
	if err := db.QueryRowContext(ctx, `SELECT min(bucket) FROM message_stats_history`).Scan(&start); err != nil {
		return nil, err
	}
	var historyStart time.Time
	if start.Valid {
		historyStart = time.UnixMilli(start.Int64).UTC()
	}

	// One extra day: the hour buckets are UTC and the local days start at
	// another hour; grouping in Go drops what lies before the first day.
	rows, err := db.QueryContext(ctx,
		`SELECT bucket, sum(count),
		        sum(CASE WHEN severity BETWEEN 0 AND ? THEN count ELSE 0 END),
		        sum(CASE WHEN severity = ? THEN count ELSE 0 END)
		 FROM message_stats_history WHERE bucket >= ? GROUP BY bucket`,
		ErrorSeverity, WarningSeverity, first.Add(-24*time.Hour).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hours []HourCount
	for rows.Next() {
		var bucket int64
		var h HourCount
		if err := rows.Scan(&bucket, &h.Total, &h.Errors, &h.Warnings); err != nil {
			return nil, err
		}
		h.Start = time.UnixMilli(bucket).UTC()
		hours = append(hours, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return GroupDays(hours, first, days, location, historyStart), nil
}

// GroupDays sums hour buckets into days local days in location, starting
// with the day of first. Each bucket counts for the local date of its start,
// so the 23- and 25-hour days of the DST changes need no special case. Days
// without buckets are 0; days that end before historyStart (or all days if
// historyStart is zero, i.e. there is no history yet) are NoData.
func GroupDays(hours []HourCount, first time.Time, days int, location *time.Location, historyStart time.Time) []DayCount {
	first = first.In(location)
	result := make([]DayCount, days)
	index := make(map[string]int, days)
	for i := range result {
		day := time.Date(first.Year(), first.Month(), first.Day()+i, 0, 0, 0, 0, location)
		result[i].Day = day
		result[i].NoData = historyStart.IsZero() || !nextDay(day).After(historyStart)
		index[day.Format(time.DateOnly)] = i
	}
	for _, h := range hours {
		i, ok := index[h.Start.In(location).Format(time.DateOnly)]
		if !ok {
			continue
		}
		result[i].Total += h.Total
		result[i].Errors += h.Errors
		result[i].Warnings += h.Warnings
		if h.Total > 0 {
			result[i].NoData = false
		}
	}
	return result
}

func nextDay(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, day.Location())
}
