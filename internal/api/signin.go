package api

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/config"
	"github.com/KazzyAPI/control-8/internal/redact"
	"github.com/KazzyAPI/control-8/internal/sso"
	"github.com/KazzyAPI/control-8/internal/store"
)

const (
	attemptCookie = "c8_oidc"
	attemptTTL    = 10 * time.Minute
	callbackPath  = "/auth/callback"
)

// newCompany returns the configured identity provider, or nil when nobody signs in with a company account.
func newCompany(cfg *config.Config) *sso.Provider {
	if cfg.OIDCIssuer == "" {
		return nil
	}
	return sso.New(sso.Config{Issuer: cfg.OIDCIssuer, ClientID: cfg.OIDCClientID, ClientSecret: cfg.OIDCClientSecret, RedirectURL: cfg.PublicURL + callbackPath,
		GroupsClaim: cfg.OIDCGroupsClaim, Scopes: cfg.OIDCScopes, Organizations: cfg.OIDCOrganizations})
}

// signInOptions tells the login page, before anybody is signed in, how people sign in (AUTH-009). What is wrong with the provider is only
// for global admins, and so is the time it takes to find out.
func (s *server) signInOptions(w http.ResponseWriter, r *http.Request) {
	options := SignInOptions{CallbackURL: s.cfg.PublicURL + callbackPath, BreakGlass: s.cfg.BreakglassHash != ""}
	if s.company != nil {
		options.Provider = &s.cfg.OIDCName
		if p, err := s.identify(r); err == nil && p.Global() {
			if err := s.company.Check(); err != nil {
				problem := redact.Text(err.Error())
				options.Problem = &problem
			}
		}
	}
	_ = writeJSON(w, http.StatusOK, options)
}

// signInFailed sends the browser back to the login page, which explains the reason. What the provider said is only in the log.
func (s *server) signInFailed(w http.ResponseWriter, r *http.Request, outcome, reason string, err error) {
	if err != nil {
		s.log.Warn("company sign-in", "request_id", r.Header.Get(requestIDHeader), "reason", reason, "err", redact.Text(err.Error()))
	}
	if outcome != "" {
		s.stranger(r, caller{}, audit.Event{Action: "auth.login", TargetType: "user", Outcome: outcome, Details: audit.Details{Reason: reason}})
	}
	http.Redirect(w, r, "/login?error="+reason, http.StatusSeeOther)
}

// companyLogin sends somebody to the identity provider. The secrets of the attempt travel in a short-lived cookie (AUTH-002).
func (s *server) companyLogin(w http.ResponseWriter, r *http.Request) {
	if s.company == nil {
		s.signInFailed(w, r, "", "oidc_off", nil)
		return
	}
	attempt := sso.NewAttempt()
	to, err := s.company.Start(attempt)
	if err != nil {
		s.signInFailed(w, r, "", sso.Unavailable, err)
		return
	}
	http.SetCookie(w, s.cookie(s.hostCookie(attemptCookie), strings.Join([]string{attempt.State, attempt.Nonce, attempt.Verifier}, "."), "/", attemptTTL))
	http.Redirect(w, r, to, http.StatusFound)
}

// attempt takes the secrets of a sign-in out of the browser: they work once. ok is false unless the person came back from the sign-in that
// began in this browser.
func (s *server) attempt(w http.ResponseWriter, r *http.Request) (a sso.Attempt, ok bool) {
	kept := strings.Split(s.cookieValue(r, attemptCookie), ".")
	http.SetCookie(w, s.cookie(s.hostCookie(attemptCookie), "", "/", -1))
	if len(kept) != 3 || subtle.ConstantTimeCompare([]byte(kept[0]), []byte(r.URL.Query().Get("state"))) != 1 {
		return a, false
	}
	return sso.Attempt{State: kept[0], Nonce: kept[1], Verifier: kept[2]}, true
}

// companyCallback is where the identity provider sends people back to. It stores the person with their groups and starts a session.
func (s *server) companyCallback(w http.ResponseWriter, r *http.Request) {
	if s.company == nil {
		s.signInFailed(w, r, "", "oidc_off", nil)
		return
	}
	attempt, ok := s.attempt(w, r)
	if !ok {
		s.signInFailed(w, r, audit.Denied, "invalid_state", nil)
		return
	}
	q := r.URL.Query()
	if q.Has("error") {
		s.signInFailed(w, r, audit.Denied, "idp_refused", errors.New(q.Get("error")+": "+q.Get("error_description")))
		return
	}
	who, err := s.company.Finish(r.Context(), q.Get("code"), attempt)
	if err != nil {
		outcome, reason := audit.Failed, "internal"
		var why *sso.Failure
		if errors.As(err, &why) {
			reason = why.Reason
		}
		if reason == sso.WrongOrganization {
			outcome = audit.Denied
		}
		s.signInFailed(w, r, outcome, reason, err)
		return
	}
	p, err := s.welcome(w, who)
	if err != nil {
		s.signInFailed(w, r, audit.Failed, "internal", err)
		return
	}
	s.audit(r, p, audit.Event{Action: "auth.login", TargetType: "user", TargetID: p.ID, Details: audit.Details{Groups: p.Groups}})
	to := "/"
	if ok, err := s.hasAccess(p); err == nil && !ok {
		to = "/no-access"
	}
	http.Redirect(w, r, to, http.StatusFound)
}

// welcome stores the person with their current groups (AUTH-003, AUTH-004) and starts a session.
func (s *server) welcome(w http.ResponseWriter, who sso.Person) (caller, error) {
	user, err := store.Value[string](s.db, `INSERT INTO "user"(id,issuer,subject,email,display_name,groups,last_login_at) VALUES(?,?,?,?,?,?,?)
		ON CONFLICT(issuer,subject) DO UPDATE SET email=excluded.email,display_name=excluded.display_name,groups=excluded.groups,last_login_at=excluded.last_login_at
		RETURNING id`, auth.NewID("usr"), who.Issuer, who.Subject, who.Email, who.Name, store.JSON(who.Groups), store.Ts(s.now()))
	if err != nil {
		return caller{}, err
	}
	if err := s.signIn(w, user, methodOIDC, sessionTTL); err != nil {
		return caller{}, err
	}
	return s.as(&auth.Principal{ID: user, UserID: user, Display: who.Name, AuthMethod: methodOIDC, Groups: who.Groups}), nil
}

// hasAccess reports whether there is anything for this person: a role somewhere, or something to approve (AUTH-006).
func (s *server) hasAccess(p caller) (bool, error) {
	if p.Anywhere() {
		return true, nil
	}
	return store.Value[bool](s.db, `SELECT EXISTS (SELECT 1 FROM namespace WHERE approver_group IN (SELECT value FROM json_each(?1)))
		OR EXISTS (SELECT 1 FROM product WHERE approver_group IN (SELECT value FROM json_each(?1)))`, store.JSON(p.Groups))
}
