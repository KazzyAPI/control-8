// Package store opens SQLite, applies the embedded migrations (D-02) and holds the query helpers the other packages share.
package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrations embed.FS

// Open opens the database at path with WAL, foreign keys and a busy timeout, then migrates it. The pool has one connection, because
// SQLite has a single writer: read every row of a query before starting the next one, which List does.
func Open(path string) (*sql.DB, error) {
	dsn := "file:" + path + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := Migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Migrate applies the NNNN_name.sql files that have not run yet, in order; running it again changes nothing. Foreign keys are off
// meanwhile, which lets a migration rebuild a table (SQLite's 12-step ALTER). The pragma does nothing inside a transaction, so it is
// set around the whole run, on a connection of its own.
func Migrate(db *sql.DB) (err error) {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version TEXT PRIMARY KEY, applied_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')))`); err != nil {
		return err
	}
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `PRAGMA foreign_keys=OFF`); err != nil {
		return err
	}
	defer func() {
		if _, e := conn.ExecContext(ctx, `PRAGMA foreign_keys=ON`); err == nil {
			err = e
		}
	}()
	files, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := migrate(ctx, conn, f.Name()); err != nil {
			return fmt.Errorf("migration %s: %w", f.Name(), err)
		}
	}
	return nil
}

// migrate applies one file and records it in the same transaction.
func migrate(ctx context.Context, conn *sql.Conn, name string) error {
	var done int
	if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM schema_migrations WHERE version=?`, name).Scan(&done); err != nil || done > 0 {
		return err
	}
	script, err := migrations.ReadFile("migrations/" + name)
	if err != nil {
		return err
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(string(script)); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO schema_migrations(version) VALUES(?)`, name); err != nil {
		return err
	}
	return tx.Commit()
}

// Ts formats t as the fixed-width UTC string used in every time column, so text order is time order.
func Ts(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

// Time reads a time column back; the zero time stands for an empty or unreadable one.
func Time(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}
