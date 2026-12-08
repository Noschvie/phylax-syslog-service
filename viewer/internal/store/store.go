// SPDX-FileCopyrightText: 2026 Noschvie
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package store reads the message database written by the Phylax Syslog
// Service. The schema is documented in docs/database.md; the viewer never
// writes to the database.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync"

	_ "modernc.org/sqlite" // database/sql driver "sqlite", pure Go
)

const (
	// ApplicationID marks a Phylax message store ("PHLX").
	ApplicationID = 0x50484C58
	// SchemaVersion is the schema version this viewer understands.
	SchemaVersion = 5
)

// UnavailableError means the database cannot be used (yet): missing file,
// foreign file or unsupported schema version. The message is shown to the user.
type UnavailableError struct {
	Reason string
}

func (e *UnavailableError) Error() string { return e.Reason }

// IsUnavailable reports whether err is an UnavailableError.
func IsUnavailable(err error) bool {
	var target *UnavailableError
	return errors.As(err, &target)
}

// Store is a read-only connection pool to the message database. It connects
// lazily, so the viewer can start before the service has created the file.
type Store struct {
	path string

	mu sync.Mutex
	db *sql.DB
}

// New returns a store for the database file at path.
func New(path string) *Store {
	return &Store{path: path}
}

// Path is the database file.
func (s *Store) Path() string { return s.path }

// Close closes the connection pool.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db == nil {
		return nil
	}
	err := s.db.Close()
	s.db = nil
	return err
}

// Check opens the database if necessary and verifies identification and schema version.
func (s *Store) Check(ctx context.Context) error {
	_, err := s.conn(ctx)
	return err
}

// conn returns the open pool, opening and checking the database on first use.
func (s *Store) conn(ctx context.Context) (*sql.DB, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.db != nil {
		return s.db, nil
	}

	if _, err := os.Stat(s.path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, &UnavailableError{Reason: fmt.Sprintf(
				"The message database %s does not exist yet. Set SYSLOG_DB_ENABLED=true for the syslog service.", s.path)}
		}
		return nil, &UnavailableError{Reason: fmt.Sprintf("The message database %s cannot be read: %v", s.path, err)}
	}

	// mode=ro: the viewer never writes. query_only rejects writes even if the
	// file permissions would allow them. busy_timeout waits for the writer's
	// checkpoints instead of failing.
	dsn := (&url.URL{
		Scheme: "file",
		Opaque: s.path,
		RawQuery: url.Values{
			"mode":    {"ro"},
			"_pragma": {"busy_timeout(5000)", "query_only(true)"},
		}.Encode(),
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)

	if err := verifySchema(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	s.db = db
	return db, nil
}

func verifySchema(ctx context.Context, db *sql.DB) error {
	var applicationID, version int64
	if err := db.QueryRowContext(ctx, "PRAGMA application_id").Scan(&applicationID); err != nil {
		return &UnavailableError{Reason: fmt.Sprintf("The message database cannot be opened: %v", err)}
	}
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return &UnavailableError{Reason: fmt.Sprintf("The message database cannot be opened: %v", err)}
	}
	if applicationID != ApplicationID {
		return &UnavailableError{Reason: "The file is not a Phylax message database (wrong application_id)."}
	}
	if version != SchemaVersion {
		return &UnavailableError{Reason: fmt.Sprintf(
			"The message database has schema version %d; this viewer supports version %d. Use viewer and service images of the same release.",
			version, SchemaVersion)}
	}
	return nil
}

// SizeBytes returns the size of the database file including the WAL file.
func (s *Store) SizeBytes() int64 {
	var total int64
	for _, suffix := range []string{"", "-wal"} {
		if info, err := os.Stat(s.path + suffix); err == nil {
			total += info.Size()
		}
	}
	return total
}
