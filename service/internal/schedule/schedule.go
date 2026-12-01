// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package schedule computes the times of daily jobs.
package schedule

import "time"

// NextDaily returns the next hour:minute in the location of now, strictly
// after now. Uses calendar arithmetic, so it stays at the same wall-clock
// time across daylight saving changes.
func NextDaily(now time.Time, hour, minute int) time.Time {
	next := time.Date(now.Year(), now.Month(), now.Day(), hour, minute, 0, 0, now.Location())
	if !next.After(now) {
		next = time.Date(now.Year(), now.Month(), now.Day()+1, hour, minute, 0, 0, now.Location())
	}
	return next
}
