package api

import (
	"crypto/subtle"
	"net/http"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
)

const (
	cookieName  = "c8_session"
	sessionTTL  = 8 * time.Hour
	csrfHeader  = "X-CSRF-Token"
	methodOIDC  = "oidc"
	methodGlass = "break_glass"
)

// caller is who makes a request, with their roles as they were when it came in. The zero value is somebody who is not signed in.
type caller struct {
	*auth.Principal
	authz.Access
}

// as reads the roles of a principal.
func (s *server) as(p *auth.Principal) caller { return caller{p, authz.Load(s.db, p)} }

// handler answers one request or returns why it does not.
type handler func(w http.ResponseWriter, r *http.Request, p caller) error

// api is the front door of /api/v1: who is it (401), does a cookie write come from our own page (API-004), and then the handler, which
// checks the role.
func (s *server) api(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength == 0 {
			patient(w)
		}
		p, err := s.identify(r)
		if err == nil {
			err = h(w, r, p)
		}
		if err != nil {
			s.fail(w, r, p, err)
		}
	}
}

func (s *server) identify(r *http.Request) (caller, error) {
	who, err := auth.Authenticate(s.db, r.Header.Get("Authorization"), s.cookieValue(r, cookieName), s.now())
	if err != nil {
		return caller{}, refuse(http.StatusUnauthorized, "unauthenticated", "authentication required")
	}
	p := s.as(who)
	reads := r.Method == http.MethodGet || r.Method == http.MethodHead
	if !reads && !p.IsToken() && subtle.ConstantTimeCompare([]byte(r.Header.Get(csrfHeader)), []byte(p.CSRF)) != 1 {
		return p, denied(forbid("csrf_failed", "missing or invalid "+csrfHeader), audit.Event{Action: "csrf.check", Details: audit.Details{Path: r.URL.Path}})
	}
	return p, nil
}

// cookie builds a cookie that scripts cannot read and that only travels over https, unless Control 8 itself runs on http for
// development. A negative ttl deletes it.
func (s *server) cookie(name, value, path string, ttl time.Duration) *http.Cookie {
	c := &http.Cookie{Name: name, Value: value, Path: path, HttpOnly: true, Secure: s.cfg.SecureCookies(), SameSite: http.SameSiteLaxMode, MaxAge: int(ttl / time.Second)}
	if ttl < 0 {
		c.MaxAge = -1
	}
	return c
}

// hostCookie is the name under which browsers keep a cookie. Over https its prefix makes them refuse one that a neighbouring host set.
func (s *server) hostCookie(name string) string {
	if s.cfg.SecureCookies() {
		return "__Host-" + name
	}
	return name
}

func (s *server) cookieValue(r *http.Request, name string) string {
	c, err := r.Cookie(s.hostCookie(name))
	if err != nil {
		return ""
	}
	return c.Value
}

// signIn starts a session (AUTH-005).
func (s *server) signIn(w http.ResponseWriter, userID, method string, ttl time.Duration) error {
	value, _, err := auth.NewSession(s.db, userID, method, ttl, s.now())
	if err != nil {
		return err
	}
	http.SetCookie(w, s.cookie(s.hostCookie(cookieName), value, "/", ttl))
	return nil
}

// logout ends the session (AUTH-005).
func (s *server) logout(w http.ResponseWriter, r *http.Request, p caller) error {
	if p.IsToken() {
		return bad("no_session", "not a session")
	}
	if err := auth.DeleteSession(s.db, s.cookieValue(r, cookieName)); err != nil {
		return err
	}
	http.SetCookie(w, s.cookie(s.hostCookie(cookieName), "", "/", -1))
	s.audit(r, p, audit.Event{Action: "auth.logout", TargetType: "user", TargetID: p.ID})
	return noContent(w)
}
