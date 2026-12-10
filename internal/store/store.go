// Package store is the SQLite persistence layer.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	DB *sql.DB
}

var ErrNotFound = errors.New("nem található")

const schema = `
CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY,
	username TEXT NOT NULL UNIQUE COLLATE NOCASE,
	display_name TEXT NOT NULL,
	password_hash TEXT NOT NULL,
	is_admin INTEGER NOT NULL DEFAULT 0,
	punches_enabled INTEGER NOT NULL DEFAULT 0,
	active INTEGER NOT NULL DEFAULT 1,
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS sessions (
	token_hash TEXT PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	created_at INTEGER NOT NULL,
	expires_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS projects (
	id INTEGER PRIMARY KEY,
	name TEXT NOT NULL,
	client TEXT NOT NULL DEFAULT '',
	address TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS project_aliases (
	id INTEGER PRIMARY KEY,
	project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	alias TEXT NOT NULL,
	alias_key TEXT NOT NULL UNIQUE
);
CREATE TABLE IF NOT EXISTS entries (
	id INTEGER PRIMARY KEY,
	author_id INTEGER NOT NULL REFERENCES users(id),
	date TEXT NOT NULL,
	day_part TEXT NOT NULL DEFAULT '',
	project_id INTEGER NOT NULL REFERENCES projects(id),
	description TEXT NOT NULL DEFAULT '',
	overtime_override_min INTEGER,
	site_line TEXT NOT NULL DEFAULT '',
	raw_block TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL,
	updated_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS entries_date ON entries(date);
CREATE INDEX IF NOT EXISTS entries_author_date ON entries(author_id, date);
CREATE INDEX IF NOT EXISTS entries_project ON entries(project_id);
CREATE TABLE IF NOT EXISTS materials (
	id INTEGER PRIMARY KEY,
	key TEXT NOT NULL UNIQUE,
	name TEXT NOT NULL,
	default_unit TEXT NOT NULL DEFAULT 'db'
);
CREATE TABLE IF NOT EXISTS material_orders (
	id INTEGER PRIMARY KEY,
	project_id INTEGER NOT NULL REFERENCES projects(id),
	material_id INTEGER NOT NULL REFERENCES materials(id),
	qty REAL NOT NULL,
	unit TEXT NOT NULL,
	ordered_on TEXT NOT NULL,
	supplier TEXT NOT NULL DEFAULT '',
	note TEXT NOT NULL DEFAULT '',
	created_by INTEGER NOT NULL REFERENCES users(id),
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS orders_project ON material_orders(project_id);
CREATE TABLE IF NOT EXISTS material_uses (
	id INTEGER PRIMARY KEY,
	entry_id INTEGER NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
	material_id INTEGER NOT NULL REFERENCES materials(id),
	qty REAL NOT NULL,
	unit TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS uses_entry ON material_uses(entry_id);
CREATE TABLE IF NOT EXISTS work_punches (
	id INTEGER PRIMARY KEY,
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	ts INTEGER NOT NULL,
	kind TEXT NOT NULL CHECK (kind IN ('start','stop','pause','continue')),
	note TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS punches_user_ts ON work_punches(user_id, ts);
CREATE TABLE IF NOT EXISTS day_overrides (
	user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
	date TEXT NOT NULL,
	hours_min INTEGER,
	overtime_min INTEGER,
	PRIMARY KEY (user_id, date)
);
CREATE TABLE IF NOT EXISTS holidays (
	date TEXT PRIMARY KEY,
	name TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS warehouse_movements (
	id INTEGER PRIMARY KEY,
	material_id INTEGER NOT NULL REFERENCES materials(id),
	qty REAL NOT NULL,
	unit TEXT NOT NULL,
	moved_on TEXT NOT NULL,
	note TEXT NOT NULL DEFAULT '',
	project_id INTEGER REFERENCES projects(id),
	created_by INTEGER NOT NULL REFERENCES users(id),
	created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS warehouse_moved_on ON warehouse_movements(moved_on);
CREATE INDEX IF NOT EXISTS warehouse_material ON warehouse_movements(material_id);
`

// Open opens (and migrates) the database at path.
func Open(path string) (*Store, error) {
	dsn := "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("séma: %w", err)
	}
	if err := addColumnIfMissing(db, "projects", "status", "TEXT NOT NULL DEFAULT ''"); err != nil {
		db.Close()
		return nil, fmt.Errorf("migráció: %w", err)
	}
	for _, c := range [][3]string{
		{"projects", "materials_note", "TEXT NOT NULL DEFAULT ''"},
		{"projects", "tools", "TEXT NOT NULL DEFAULT ''"},
		{"entries", "tools", "TEXT NOT NULL DEFAULT ''"},
		{"entries", "materials_text", "TEXT NOT NULL DEFAULT ''"},
	} {
		if err := addColumnIfMissing(db, c[0], c[1], c[2]); err != nil {
			db.Close()
			return nil, fmt.Errorf("migráció: %w", err)
		}
	}
	return &Store{DB: db}, nil
}

func addColumnIfMissing(db *sql.DB, table, col, def string) error {
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		return err
	}
	has := false
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == col {
			has = true
		}
	}
	rows.Close()
	if has {
		return nil
	}
	_, err = db.Exec("ALTER TABLE " + table + " ADD COLUMN " + col + " " + def)
	return err
}

func (s *Store) Close() error { return s.DB.Close() }

// Backup writes a consistent copy of the database to path (VACUUM INTO).
func (s *Store) Backup(path string) error {
	_, err := s.DB.Exec("VACUUM INTO ?", path)
	return err
}

func now() int64 { return time.Now().Unix() }

// Tx runs fn in a transaction.
func (s *Store) Tx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// Querier is satisfied by *sql.DB and *sql.Tx.
type Querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

func placeholders(n int) string {
	if n == 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
