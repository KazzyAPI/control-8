package auth

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/store"
)

// TokenDef is one C8_TOKENS entry (AUTH-031).
type TokenDef struct {
	Name      string  `json:"name"`
	OwnerSub  string  `json:"owner_sub"`
	Namespace *string `json:"namespace"`
	Role      string  `json:"role"`
	SHA256    string  `json:"sha256"`
	ExpiresAt string  `json:"expires_at"`
}

const maxTokenDays = 365

var hex64 = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Roles lists the role names from lowest to highest.
var Roles = []string{"viewer", "operator", "admin", "global_admin"}

// ValidRole reports whether r is one of Roles.
func ValidRole(r string) bool { return slices.Contains(Roles, r) }

// ParseTokens validates the C8_TOKENS entries. Errors name the entry, never a hash (AUTH-031).
func ParseTokens(raw []json.RawMessage, now time.Time) ([]TokenDef, error) {
	var out []TokenDef
	names, hashes := map[string]bool{}, map[string]bool{}
	for i, r := range raw {
		var t TokenDef
		dec := json.NewDecoder(bytes.NewReader(r))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&t); err != nil {
			return nil, fmt.Errorf("C8_TOKENS[%d]: invalid entry: %w", i, err)
		}
		msg := t.problem(now)
		switch {
		case msg != "":
		case names[t.Name]:
			msg = "duplicate name"
		case hashes[t.SHA256]:
			msg = "duplicate sha256"
		}
		if msg != "" {
			return nil, fmt.Errorf("C8_TOKENS[%d] %q: %s", i, t.Name, msg)
		}
		names[t.Name], hashes[t.SHA256] = true, true
		out = append(out, t)
	}
	return out, nil
}

// problem says what is wrong with one entry on its own; "" means nothing is.
func (t TokenDef) problem(now time.Time) string {
	exp, err := time.Parse(time.RFC3339, t.ExpiresAt)
	switch {
	case t.Name == "" || t.OwnerSub == "" || t.Role == "" || t.SHA256 == "" || t.ExpiresAt == "":
		return "name, owner_sub, role, sha256 and expires_at are required"
	case !ValidRole(t.Role):
		return "invalid role"
	case !hex64.MatchString(t.SHA256):
		return "sha256 must be 64 lowercase hex chars"
	case err != nil:
		return "expires_at must be RFC 3339"
	case exp.After(now.AddDate(0, 0, maxTokenDays)):
		return fmt.Sprintf("expires_at more than %d days away", maxTokenDays)
	}
	return ""
}

// SyncTokens stores the configured tokens, as hashes and metadata only, revokes the ones that are no longer configured, and audits the
// change (AUTH-033).
func SyncTokens(db *sql.DB, defs []TokenDef, now time.Time, log *slog.Logger) error {
	live, err := store.Strings(db, `SELECT name FROM token WHERE revoked_at IS NULL ORDER BY name`)
	if err != nil {
		return err
	}
	var added, removed []string
	for _, d := range defs {
		if _, err := db.Exec(`INSERT INTO token(id,name,hash,owner_sub,namespace_id,role,expires_at) VALUES(?,?,?,?,?,?,?)
			ON CONFLICT(name) DO UPDATE SET hash=excluded.hash, owner_sub=excluded.owner_sub, namespace_id=excluded.namespace_id,
			role=excluded.role, expires_at=excluded.expires_at, revoked_at=NULL`,
			NewID("tok"), d.Name, d.SHA256, d.OwnerSub, d.Namespace, d.Role, store.Ts(store.Time(d.ExpiresAt))); err != nil {
			return err
		}
		if i := slices.Index(live, d.Name); i >= 0 {
			live = slices.Delete(live, i, i+1)
		} else {
			added = append(added, d.Name)
		}
		owner, _, err := OwnerOf(db, d.OwnerSub)
		if err != nil {
			return err
		}
		if owner == "" {
			log.Warn("token owner not resolved; token rejected until the owner logs in via OIDC", "token", d.Name)
		}
	}
	for _, n := range live {
		if _, err := db.Exec(`UPDATE token SET revoked_at=? WHERE name=?`, store.Ts(now), n); err != nil {
			return err
		}
		removed = append(removed, n)
	}
	if len(added)+len(removed) == 0 {
		return nil
	}
	slices.Sort(added)
	_, err = audit.Insert(db, audit.Event{Action: "token.config_sync", Details: audit.Details{Added: added, Removed: removed}})
	return err
}

// Bootstrap gives the group global_admin when nobody has it yet (AUTH-021).
func Bootstrap(db *sql.DB, group string) error {
	if group == "" {
		return nil
	}
	n, err := store.Value[int](db, `SELECT count(*) FROM role_binding WHERE role='global_admin'`)
	if err != nil || n > 0 {
		return err
	}
	id := NewID("rb")
	if _, err := db.Exec(`INSERT INTO role_binding(id,idp_group,namespace_id,role) VALUES(?,?,NULL,'global_admin')`, id, group); err != nil {
		return err
	}
	_, err = audit.Insert(db, audit.Event{Action: "role_binding.create", TargetType: "role_binding", TargetID: id,
		Details: audit.Details{Group: group, Bootstrap: true}})
	return err
}
