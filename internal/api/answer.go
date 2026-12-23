package api

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/redact"
	"github.com/KazzyAPI/control-8/internal/store"
)

const (
	maxBody      = 1 << 20
	defaultLimit = 50
	maxLimit     = 200
)

// refusal is the error with which a handler turns a request down: the answer to the caller, and the entry for the audit log if there
// is one. Any other error a handler returns is a fault of the server.
type refusal struct {
	Problem
	entry *audit.Event
}

func (e *refusal) Error() string { return e.Code + ": " + e.Detail }

func refuse(status int, code, detail string) *refusal {
	return &refusal{Problem: Problem{Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: detail, Code: code}}
}

func bad(code, detail string) *refusal      { return refuse(http.StatusBadRequest, code, detail) }
func invalid(detail string) *refusal        { return bad("invalid_body", detail) }
func forbid(code, detail string) *refusal   { return refuse(http.StatusForbidden, code, detail) }
func notFound() *refusal                    { return refuse(http.StatusNotFound, "not_found", "not found") }
func noSuch(what string) *refusal           { return refuse(http.StatusNotFound, "not_found", "no such "+what) }
func conflict(code, detail string) *refusal { return refuse(http.StatusConflict, code, detail) }
func unfit(code, detail string) *refusal    { return refuse(http.StatusUnprocessableEntity, code, detail) }
func unavailable(code, detail string) *refusal {
	return refuse(http.StatusServiceUnavailable, code, detail)
}

// missing turns "no such row" into the refusal no; other errors stay what they are.
func missing(err error, no *refusal) error {
	if errors.Is(err, sql.ErrNoRows) {
		return no
	}
	return err
}

// asRefusal is what a caller is told about err. Only the server log gets the text of an unexpected error.
func asRefusal(err error) *refusal {
	var no *refusal
	switch {
	case errors.As(err, &no):
		return no
	case errors.Is(err, authz.ErrNotFound):
		return notFound()
	case errors.Is(err, authz.ErrForbidden):
		return forbid("forbidden", "insufficient role")
	}
	return refuse(http.StatusInternalServerError, "internal", "something went wrong; the server log has the reason")
}

// taken turns a violated UNIQUE rule into the refusal no; other errors stay what they are.
func taken(err error, no *refusal) error {
	if store.Taken(err) {
		return no
	}
	return err
}

// audited gives a refusal its audit entry, with its code as the reason unless the entry names one. A 403 always counts as denied. A fault
// passes unchanged, for the server log.
func audited(err error, outcome string, e audit.Event) error {
	no := asRefusal(err)
	if no.Status == http.StatusInternalServerError {
		return err
	}
	e.Outcome = outcome
	if no.Status == http.StatusForbidden {
		e.Outcome = audit.Denied
	}
	if e.Details.Reason == "" {
		e.Details.Reason = no.Code
	}
	no.entry = &e
	return no
}

// denied is for who may not do something, failed for what cannot be done.
func denied(err error, e audit.Event) error { return audited(err, audit.Denied, e) }
func failed(err error, e audit.Event) error { return audited(err, audit.Failed, e) }

// fail answers a request that a handler refused or could not finish.
func (s *server) fail(w http.ResponseWriter, r *http.Request, p caller, err error) {
	no := asRefusal(err)
	if no.Status == http.StatusInternalServerError {
		s.log.Error("request failed", "request_id", r.Header.Get(requestIDHeader), "method", r.Method, "path", r.URL.Path, "err", redact.Text(err.Error()))
	}
	if no.entry != nil {
		s.audit(r, p, *no.entry)
	}
	if no.Status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	_ = write(w, "application/problem+json", no.Status, no.Problem)
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	return write(w, "application/json", status, v)
}

// write encodes v and masks whatever still looks like a credential: every answer passes here (13, Redaction). Its error means that
// nothing was sent; a client that has gone away is none.
func write(w http.ResponseWriter, contentType string, status int, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(append(redact.JSON(b), '\n'))
	return nil
}

func noContent(w http.ResponseWriter) error {
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// patient lifts the server's read deadline once a request has been read, so that slow work does not end it.
func patient(w http.ResponseWriter) {
	_ = http.NewResponseController(w).SetReadDeadline(time.Time{})
}

// decode reads the body into v. It has to be JSON of at most 1 MiB without unknown fields (API-001).
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		return refuse(http.StatusRequestEntityTooLarge, "body_too_large", "request body exceeds 1 MiB")
	case errors.Is(err, io.EOF):
		return invalid("a JSON body is required")
	case err != nil:
		return invalid(err.Error())
	}
	patient(w)
	return nil
}

// decodeOptional is decode for a body that may be left out.
func decodeOptional(w http.ResponseWriter, r *http.Request, v any) error {
	if r.ContentLength == 0 {
		return nil
	}
	return decode(w, r, v)
}

// List is one page of a list; Next is the cursor of the page after it (API-006).
type List[T any] struct {
	Items []T     `json:"items"`
	Next  *string `json:"next_cursor"`
}

// Items is a list that is always complete.
type Items[T any] struct {
	Items []T `json:"items"`
}

// window is the part of a list that was asked for: at most limit items after a position.
type window struct {
	limit int
	after string
}

func badCursor() *refusal { return bad("invalid_query", "bad cursor") }

// page reads ?limit= (50, at most 200) and the opaque ?cursor= (API-006).
func page(r *http.Request) (window, error) {
	q := r.URL.Query()
	win := window{limit: defaultLimit}
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > maxLimit {
			return win, bad("invalid_query", "limit must be 1..200")
		}
		win.limit = n
	}
	after, err := base64.RawURLEncoding.DecodeString(q.Get("cursor"))
	if err != nil {
		return win, badCursor()
	}
	win.after = string(after)
	return win, nil
}

// number is the position in a list that is ordered by a number; start is where the list begins.
func (win window) number(start int64) (int64, error) {
	if win.after == "" {
		return start, nil
	}
	n, err := strconv.ParseInt(win.after, 10, 64)
	if err != nil {
		return 0, badCursor()
	}
	return n, nil
}

// sized reports whether a text has min to max characters.
func sized(text string, min, max int) bool {
	n := utf8.RuneCountInString(text)
	return n >= min && n <= max
}

// newestFirst is the position above every row, where a list starts that goes backwards.
const newestFirst = int64(1) << 62

// every shows each row as it is, for lists that the query has already limited to what the caller may see.
func every[T any](v T) (T, bool) { return v, true }

// pageOf builds a page of the rows that show accepts. The rows start after the window's position; key is the position of a row.
func pageOf[R, T any](rows []R, win window, key func(R) string, show func(R) (T, bool)) List[T] {
	out := List[T]{Items: []T{}}
	last := ""
	for _, row := range rows {
		v, ok := show(row)
		if !ok {
			continue
		}
		if len(out.Items) == win.limit {
			next := base64.RawURLEncoding.EncodeToString([]byte(last))
			out.Next = &next
			break
		}
		out.Items = append(out.Items, v)
		last = key(row)
	}
	return out
}
