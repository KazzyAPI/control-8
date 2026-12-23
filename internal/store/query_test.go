package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

// TestQueryHelpers covers what every package relies on: rows are closed before List returns, a missing row is reported, a failed
// transaction leaves nothing behind and does not keep the only connection.
func TestQueryHelpers(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "q.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	add := `INSERT INTO target(id,name,kind,environment_tier) VALUES(?,?,'kubernetes','prod')`
	boom := errors.New("boom")
	if err := Tx(db, func(tx *sql.Tx) error {
		if _, err := Exec(tx, add, "t0", "gone"); err != nil {
			return err
		}
		return boom
	}); err != boom {
		t.Fatalf("Tx returned %v", err)
	}
	func() {
		defer func() { _ = recover() }()
		_ = Tx(db, func(*sql.Tx) error { panic("half way") })
	}()
	for _, n := range []string{"a", "b"} {
		if c, err := Exec(db, add, "t"+n, n); err != nil || c != 1 {
			t.Fatalf("insert: %d %v", c, err)
		}
	}
	names, err := Strings(db, `SELECT name FROM target ORDER BY name`)
	if err != nil || len(names) != 2 || names[0] != "a" {
		t.Fatalf("Strings = %v, %v", names, err)
	}
	if _, err := Value[int](db, `SELECT 1 FROM target WHERE name='zz'`); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("a missing row must be sql.ErrNoRows, got %v", err)
	}
	if _, err := Strings(db, `SELECT nope FROM target`); err == nil {
		t.Fatal("a broken query must be an error, not an empty list")
	}
	if Null("") != nil || Text(Null("x")) != "x" || Text(nil) != "" {
		t.Fatal("Null and Text do not mirror each other")
	}
}
