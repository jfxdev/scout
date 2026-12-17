// Package app holds the Scout domain: profiles, game pages, editions and the
// links between editions and torrents.
package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/jfxdev/scout/internal/content"
	_ "modernc.org/sqlite"
)

var (
	ErrNotFound = errors.New("registro não encontrado")
	ErrConflict = errors.New("conflito com um registro existente")
)

// ValidationError is a problem in what the operator sent.
type ValidationError string

func (e ValidationError) Error() string { return string(e) }

// schema holds one entry per database version. Append only.
var schema = []string{`
CREATE TABLE profiles (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL,
  config TEXT NOT NULL DEFAULT '{}'
);
CREATE TABLE feed_profiles (
  feed_id INTEGER PRIMARY KEY,
  feed_url TEXT NOT NULL,
  profile_id INTEGER NOT NULL REFERENCES profiles(id)
);
CREATE TABLE games (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  profile_id INTEGER NOT NULL REFERENCES profiles(id),
  title TEXT NOT NULL,
  match_key TEXT NOT NULL
);
CREATE INDEX games_match ON games(profile_id, match_key);
CREATE TABLE editions (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  game_id INTEGER NOT NULL REFERENCES games(id)
);
CREATE TABLE publications (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  profile_id INTEGER NOT NULL REFERENCES profiles(id),
  edition_id INTEGER REFERENCES editions(id),
  feed_id INTEGER NOT NULL,
  feed_title TEXT NOT NULL,
  item_id TEXT NOT NULL,
  url TEXT NOT NULL,
  title TEXT NOT NULL,
  match_key TEXT NOT NULL,
  published_at INTEGER NOT NULL,
  processed_at INTEGER NOT NULL,
  parsed TEXT NOT NULL,
  UNIQUE(profile_id, item_id)
);
CREATE INDEX publications_url ON publications(profile_id, url);
CREATE INDEX publications_edition ON publications(edition_id);
CREATE TABLE torrent_links (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  edition_id INTEGER NOT NULL REFERENCES editions(id),
  worker_id TEXT NOT NULL,
  hash TEXT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL DEFAULT '',
  progress REAL NOT NULL DEFAULT 0,
  last_seen_at INTEGER NOT NULL DEFAULT 0,
  UNIQUE(edition_id, worker_id, hash)
);
CREATE TABLE add_attempts (
  request_id TEXT PRIMARY KEY,
  edition_id INTEGER NOT NULL REFERENCES editions(id),
  worker_id TEXT NOT NULL,
  hashes TEXT NOT NULL,
  status TEXT NOT NULL,
  message TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY,
  subject TEXT NOT NULL,
  csrf TEXT NOT NULL,
  expires_at INTEGER NOT NULL
);
INSERT INTO profiles(slug, name, kind, config) VALUES ('spoongirl', 'SpoonGirl', 'game', '{}');
`, `
-- SpoonGirl suggests Gardarr's games category unless the operator chose one.
-- Only new additions use it; the spelling sent is the one already in use.
UPDATE profiles SET config = json_set(config, '$.torrent_category', 'Games')
WHERE slug = 'spoongirl' AND json_valid(config)
  AND COALESCE(json_extract(config, '$.torrent_category'), '') = '';
`, `
-- SpoonGirl adds torrents only from the magnets of its publications, unless
-- the operator already chose. Profiles without the setting allow every source.
UPDATE profiles SET config = json_set(config, '$.torrent_sources', json('["publication"]'))
WHERE slug = 'spoongirl' AND json_valid(config)
  AND json_type(config, '$.torrent_sources') IS NULL;
`}

// Open opens the database in dir and brings it to the current version.
func Open(ctx context.Context, dir string) (*sql.DB, error) {
	// A relative path would be read as the authority of the file: URI.
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("data directory: %w", err)
	}
	dsn := url.URL{Scheme: "file", Path: filepath.Join(dir, "scout.db")}
	dsn.RawQuery = "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	// A single connection keeps writes serialized. Callers must close rows
	// before running another statement.
	db.SetMaxOpenConns(1)
	var version int
	if err := db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		db.Close()
		return nil, fmt.Errorf("opening database: %w", err)
	}
	if version < 0 || version > len(schema) {
		db.Close()
		return nil, fmt.Errorf("database version %d is not supported by this Scout (%d)", version, len(schema))
	}
	for ; version < len(schema); version++ {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			db.Close()
			return nil, err
		}
		_, err = tx.ExecContext(ctx, schema[version]+fmt.Sprintf("; PRAGMA user_version = %d", version+1))
		if err == nil {
			err = tx.Commit()
		} else {
			tx.Rollback()
		}
		if err != nil {
			db.Close()
			return nil, fmt.Errorf("migrating database to version %d: %w", version+1, err)
		}
	}
	// An addition interrupted by a restart has an unknown outcome.
	if _, err := db.ExecContext(ctx, "UPDATE add_attempts SET status = ? WHERE status = ?", AttemptUnknown, AttemptPending); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func unmarshalParsed(raw string) content.Parsed {
	var p content.Parsed
	// A row written by another version still yields an empty, valid value.
	_ = json.Unmarshal([]byte(raw), &p)
	return p
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func fromUnix(v int64) *time.Time {
	if v <= 0 {
		return nil
	}
	t := time.Unix(v, 0).UTC()
	return &t
}

// query runs a statement and scans every row, closing before returning.
func query[T any](ctx context.Context, db querier, scan func(*sql.Rows) (T, error), stmt string, args ...any) ([]T, error) {
	rows, err := db.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}
