package store

import "database/sql"

// Row is one result row.
type Row interface{ Scan(dest ...any) error }

// Queryer is a database or a transaction on it.
type Queryer interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// List reads every row of a query. The rows are closed when it returns, so the caller may query again for each item.
func List[T any](db Queryer, scan func(Row) (T, error), query string, args ...any) ([]T, error) {
	rows, err := db.Query(query, args...)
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

// Column is the scan function of a query with a single column.
func Column[T any](r Row) (v T, err error) {
	err = r.Scan(&v)
	return v, err
}

// Strings lists a single text column.
func Strings(db Queryer, query string, args ...any) ([]string, error) {
	return List(db, Column[string], query, args...)
}

// Value reads the single value of a query such as a count. A query without a row is sql.ErrNoRows.
func Value[T any](db Queryer, query string, args ...any) (T, error) {
	return Column[T](db.QueryRow(query, args...))
}

// Exec runs a statement and returns how many rows it changed.
func Exec(db Queryer, query string, args ...any) (int64, error) {
	res, err := db.Exec(query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Tx runs fn in a transaction that commits when fn returns nil and rolls back otherwise, also on a panic. The pool has one
// connection, so fn must only use tx.
func Tx(db *sql.DB, fn func(tx *sql.Tx) error) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Table is a SELECT with the function that reads one of its rows.
type Table[T any] struct {
	Select string
	Scan   func(Row) (T, error)
}

// One returns the first row that matches; no match is sql.ErrNoRows.
func (t Table[T]) One(db Queryer, where string, args ...any) (T, error) {
	return t.Scan(db.QueryRow(t.Select+" "+where, args...))
}

// All returns every row that matches.
func (t Table[T]) All(db Queryer, where string, args ...any) ([]T, error) {
	return List(db, t.Scan, t.Select+" "+where, args...)
}

// Null is the column value of an optional text: NULL when it is empty.
func Null(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// Text is the reverse of Null.
func Text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Tier is the SQL expression for the effective tier, the strictest of environment, namespace and target. The query has to join them
// as e, n and t; one that is missing does not count.
const Tier = `CASE WHEN n.environment_tier='prod' OR t.environment_tier='prod' OR e.tier='prod' THEN 'prod' ELSE 'non-prod' END`
