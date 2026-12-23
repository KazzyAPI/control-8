package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/KazzyAPI/control-8/internal/store"
)

// ErrUnauthenticated is the only answer to a missing, wrong, expired or revoked credential.
var ErrUnauthenticated = errors.New("unauthenticated")

// Principal is the authenticated caller.
type Principal struct {
	ID, Display, AuthMethod, CSRF string
	// UserID is the person: the user id for sessions, the owner's for tokens (MEM-001). Pipelines have none.
	UserID string
	// Groups are the person's groups at the last sign-in; a token has its owner's (AUTH-032).
	Groups     []string
	BreakGlass bool
	// TokenRole and TokenNS limit a token; an empty TokenNS means every namespace.
	TokenRole, TokenNS string
}

// IsToken reports whether the caller used a static API token.
func (p *Principal) IsToken() bool { return p.AuthMethod == "token" }

// NewID returns prefix_ and 16 lowercase base32 characters (D-24).
func NewID(prefix string) string { return prefix + "_" + strings.ToLower(rand.Text()[:16]) }

// secret returns 52 random base32 characters, 260 bits.
func secret() string { return rand.Text() + rand.Text() }

// GenToken returns a new plaintext token and its SHA-256 hex (AUTH-030).
func GenToken() (plain, hash string) {
	plain = "c8_" + secret()
	return plain, HashToken(plain)
}

// HashToken is the SHA-256 hex under which tokens and sessions are stored.
func HashToken(plain string) string {
	h := sha256.Sum256([]byte(plain))
	return hex.EncodeToString(h[:])
}

// NewSession stores a session, only as a hash, and returns the cookie value and the CSRF token (AUTH-005). Expired sessions are
// removed on the way.
func NewSession(db store.Queryer, userID, method string, ttl time.Duration, now time.Time) (cookie, csrf string, err error) {
	if _, err = db.Exec(`DELETE FROM session WHERE expires_at<=?`, store.Ts(now)); err != nil {
		return "", "", err
	}
	cookie, csrf = secret(), rand.Text()
	_, err = db.Exec(`INSERT INTO session(id_hash,user_id,csrf_token,auth_method,expires_at,created_at) VALUES(?,?,?,?,?,?)`,
		HashToken(cookie), userID, csrf, method, store.Ts(now.Add(ttl)), store.Ts(now))
	return cookie, csrf, err
}

// DeleteSession ends the session of a cookie.
func DeleteSession(db store.Queryer, cookie string) error {
	_, err := db.Exec(`DELETE FROM session WHERE id_hash=?`, HashToken(cookie))
	return err
}

// Authenticate resolves a bearer token, which only counts in the header (AUTH-035), or a session cookie.
func Authenticate(db *sql.DB, header, cookie string, now time.Time) (*Principal, error) {
	if header != "" {
		plain, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || !strings.HasPrefix(plain, "c8_") {
			return nil, ErrUnauthenticated
		}
		return byToken(db, plain, now)
	}
	if cookie == "" {
		return nil, ErrUnauthenticated
	}
	var p Principal
	var groups string
	err := db.QueryRow(`SELECT u.id, u.display_name, s.auth_method, s.csrf_token, u.groups, u.is_break_glass
		FROM session s JOIN "user" u ON u.id=s.user_id WHERE s.id_hash=? AND s.expires_at>?`, HashToken(cookie), store.Ts(now)).
		Scan(&p.ID, &p.Display, &p.AuthMethod, &p.CSRF, &groups, &p.BreakGlass)
	if err != nil || json.Unmarshal([]byte(groups), &p.Groups) != nil {
		return nil, ErrUnauthenticated
	}
	p.UserID = p.ID
	return &p, nil
}

// byToken resolves a static token. Its last use is noted at most once a minute (AUTH-034), and a failure to note it refuses nobody.
func byToken(db *sql.DB, plain string, now time.Time) (*Principal, error) {
	var id, name, sub, role, exp string
	var ns *string
	err := db.QueryRow(`SELECT id,name,owner_sub,namespace_id,role,expires_at FROM token WHERE hash=? AND revoked_at IS NULL`, HashToken(plain)).
		Scan(&id, &name, &sub, &ns, &role, &exp)
	if err != nil || exp <= store.Ts(now) {
		return nil, ErrUnauthenticated
	}
	owner, groups, err := OwnerOf(db, sub)
	if err != nil || owner == "" {
		return nil, ErrUnauthenticated
	}
	_, _ = db.Exec(`UPDATE token SET last_used_at=? WHERE id=? AND (last_used_at IS NULL OR last_used_at<?)`,
		store.Ts(now), id, store.Ts(now.Add(-time.Minute)))
	return &Principal{ID: id, UserID: owner, Display: name, AuthMethod: "token", Groups: groups, TokenRole: role, TokenNS: store.Text(ns)}, nil
}

type person struct{ id, groups string }

// OwnerOf returns the only company user with this subject and their groups; the id is empty when there is none, or more than one
// (AUTH-032).
func OwnerOf(db store.Queryer, sub string) (id string, groups []string, err error) {
	people, err := store.List(db, func(r store.Row) (p person, err error) {
		return p, r.Scan(&p.id, &p.groups)
	}, `SELECT id, groups FROM "user" WHERE subject=? AND is_break_glass=0`, sub)
	if err != nil || len(people) != 1 {
		return "", nil, err
	}
	if err := json.Unmarshal([]byte(people[0].groups), &groups); err != nil {
		return "", nil, fmt.Errorf("groups of user %s: %w", people[0].id, err)
	}
	return people[0].id, groups, nil
}
