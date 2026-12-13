// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"time"
)

// ErrNotFound is returned when a message does not exist (or was deleted by retention).
var ErrNotFound = errors.New("not found")

// Message returns one message by id.
func (s *Store) Message(ctx context.Context, id int64) (Message, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return Message{}, err
	}
	rows, err := db.QueryContext(ctx, selectMessages+" WHERE id = ?", id)
	if err != nil {
		return Message{}, err
	}
	messages, err := scanMessages(rows)
	if err != nil {
		return Message{}, err
	}
	if len(messages) == 0 {
		return Message{}, ErrNotFound
	}
	return messages[0], nil
}

// Context are the messages of the same host around one message, oldest first.
type Context struct {
	Before []Message // up to n older messages
	After  []Message // up to n newer messages
}

// MessageContext returns up to n messages of the host of m before and after m,
// in order of reception (index messages_hostname_received_at_severity).
func (s *Store) MessageContext(ctx context.Context, m Message, n int) (Context, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return Context{}, err
	}
	received := m.ReceivedAt.UnixMilli()

	rows, err := db.QueryContext(ctx, selectMessages+`
		WHERE hostname = ? AND (received_at, id) < (?, ?)
		ORDER BY received_at DESC, id DESC LIMIT ?`, m.Hostname, received, m.ID, n)
	if err != nil {
		return Context{}, err
	}
	before, err := scanMessages(rows)
	if err != nil {
		return Context{}, err
	}
	slices.Reverse(before)

	rows, err = db.QueryContext(ctx, selectMessages+`
		WHERE hostname = ? AND (received_at, id) > (?, ?)
		ORDER BY received_at, id LIMIT ?`, m.Hostname, received, m.ID, n)
	if err != nil {
		return Context{}, err
	}
	after, err := scanMessages(rows)
	if err != nil {
		return Context{}, err
	}
	return Context{Before: before, After: after}, nil
}

// SimilarCount returns the number of messages of host received at or after
// since with the same tag; an empty tag counts all messages of the host
// (index messages_hostname_received_at_severity).
func (s *Store) SimilarCount(ctx context.Context, host, tag string, since time.Time) (int64, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return 0, err
	}
	query := "SELECT count(*) FROM messages WHERE hostname = ? AND received_at >= ?"
	args := []any{host, since.UnixMilli()}
	if tag != "" {
		query += " AND tag = ?"
		args = append(args, tag)
	}
	var n int64
	if err := db.QueryRowContext(ctx, query, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// Host is one row of the hosts table.
type Host struct {
	Hostname     string
	Sender       string
	FirstSeen    time.Time
	LastSeen     time.Time
	MessageCount int64
	LastSeverity int // -1 if unknown
}

// Hosts returns all hosts, most recently seen first.
func (s *Store) Hosts(ctx context.Context) ([]Host, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT hostname, coalesce(sender, ''), first_seen, last_seen, message_count,
		       coalesce(last_severity, -1)
		FROM hosts ORDER BY last_seen DESC, hostname`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hosts []Host
	for rows.Next() {
		var h Host
		var first, last int64
		if err := rows.Scan(&h.Hostname, &h.Sender, &first, &last, &h.MessageCount, &h.LastSeverity); err != nil {
			return nil, err
		}
		h.FirstSeen = time.UnixMilli(first).UTC()
		h.LastSeen = time.UnixMilli(last).UTC()
		hosts = append(hosts, h)
	}
	return hosts, rows.Err()
}

// HostTag is one tag (service) of a host, from host_tags.
type HostTag struct {
	Tag          string // "" for messages without tag
	FirstSeen    time.Time
	LastSeen     time.Time
	MessageCount int64
}

// HostTags returns the tags of every host, most recently seen first.
func (s *Store) HostTags(ctx context.Context) (map[string][]HostTag, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
		SELECT hostname, tag, first_seen, last_seen, message_count
		FROM host_tags ORDER BY hostname, last_seen DESC, tag`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tags := map[string][]HostTag{}
	for rows.Next() {
		var hostname string
		var t HostTag
		var first, last int64
		if err := rows.Scan(&hostname, &t.Tag, &first, &last, &t.MessageCount); err != nil {
			return nil, err
		}
		t.FirstSeen = time.UnixMilli(first).UTC()
		t.LastSeen = time.UnixMilli(last).UTC()
		tags[hostname] = append(tags[hostname], t)
	}
	return tags, rows.Err()
}

// LatestID returns the id of the newest message, 0 if the table is empty.
func (s *Store) LatestID(ctx context.Context) (int64, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return 0, err
	}
	var id sql.NullInt64
	if err := db.QueryRowContext(ctx, "SELECT max(id) FROM messages").Scan(&id); err != nil {
		return 0, err
	}
	return id.Int64, nil
}

// MessagesAfter returns up to limit messages with an id greater than id,
// oldest first. The live view polls with it.
func (s *Store) MessagesAfter(ctx context.Context, id int64, limit int) ([]Message, error) {
	db, err := s.conn(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, selectMessages+" WHERE id > ? ORDER BY id LIMIT ?", id, limit)
	if err != nil {
		return nil, err
	}
	return scanMessages(rows)
}
