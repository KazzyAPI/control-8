package store

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// JSONColumn is a value that the database keeps as JSON text; see JSON.
type JSONColumn struct{ v any }

// JSON reads and writes a column of JSON text. As a query argument it writes v; in Scan it reads the column into v, which then has to be
// a pointer, and NULL leaves v as it is.
func JSON(v any) JSONColumn { return JSONColumn{v} }

// Value implements driver.Valuer.
func (c JSONColumn) Value() (driver.Value, error) {
	b, err := json.Marshal(c.v)
	return string(b), err
}

// Scan implements sql.Scanner.
func (c JSONColumn) Scan(src any) error {
	switch text := src.(type) {
	case nil:
		return nil
	case string:
		return json.Unmarshal([]byte(text), c.v)
	case []byte:
		return json.Unmarshal(text, c.v)
	}
	return fmt.Errorf("a JSON column holds a %T", src)
}
