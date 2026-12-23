package api

import (
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/store"
)

const (
	glassName = "Break-glass admin"
	glassTTL  = time.Hour
	// Wrong passwords allowed per guessWindow: from one client as the nearest proxy reports it, and from one connection's address
	// (AUTH-013). Behind an ingress everybody has the same address, so the second is higher: a stranger must not be able to lock the
	// emergency sign-in for everybody else with five guesses.
	guessWindow      = 15 * time.Minute
	guessesPerClient = 5
	guessesPerPeer   = 50
	maxPasswordForm  = 1 << 10
)

// network is the address, or for IPv6 the /64 that one client has to itself; anything else is "".
func network(addr string) string {
	ip, err := netip.ParseAddr(strings.TrimSpace(addr))
	if err != nil {
		return ""
	}
	if ip = ip.Unmap(); ip.Is4() {
		return ip.String()
	}
	prefix, err := ip.Prefix(64)
	if err != nil {
		return ""
	}
	return prefix.String()
}

// origin is where a request comes from: the address of the connection, and the client that the nearest proxy put last in
// X-Forwarded-For. A client that connects directly can invent the second.
func origin(r *http.Request) (peer, client string) {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	hops := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
	return network(host), network(hops[strings.LastIndex(hops, ",")+1:])
}

// breakGlass is POST /auth/break-glass with {"password"} or the form of the login page (AUTH-010..013). The form gets its page back, a
// JSON client the problem.
func (s *server) breakGlass(w http.ResponseWriter, r *http.Request) {
	form := strings.HasPrefix(r.Header.Get("Content-Type"), "application/x-www-form-urlencoded")
	err := s.emergency(w, r, form)
	switch {
	case err != nil && form:
		http.Redirect(w, r, "/login?error="+asRefusal(err).Code, http.StatusSeeOther)
	case err != nil:
		s.fail(w, r, caller{}, err)
	case form:
		http.Redirect(w, r, "/", http.StatusSeeOther)
	default:
		_ = noContent(w)
	}
}

func (s *server) emergency(w http.ResponseWriter, r *http.Request, form bool) error {
	if s.cfg.BreakglassHash == "" {
		return refuse(http.StatusNotFound, "not_found", "break-glass is disabled")
	}
	peer, client := origin(r)
	e := audit.Event{Action: "auth.break_glass", TargetType: "user", TargetID: "breakglass", Details: audit.Details{IP: peer}}
	if client != "" {
		e.Details.IP = client + " via " + peer
	}
	no := func(reason string, answer *refusal) error {
		e.Outcome, e.Details.Reason = audit.Denied, reason
		s.stranger(r, caller{}, e)
		return answer
	}
	now, perClient, perPeer := s.now(), "client "+client+" "+peer, "peer "+peer
	if !s.guesses.take(perClient, guessesPerClient, now) || !s.guesses.take(perPeer, guessesPerPeer, now) {
		return no("rate_limited", refuse(http.StatusTooManyRequests, "rate_limited", "too many failed attempts"))
	}
	password, err := readPassword(w, r, form)
	if err != nil {
		return err
	}
	if !s.rightPassword(password) {
		return no("wrong_password", refuse(http.StatusUnauthorized, "invalid_credentials", "invalid credentials"))
	}
	s.guesses.forget(perClient, perPeer)
	id, err := store.Value[string](s.db, `INSERT INTO "user"(id,issuer,subject,display_name,is_break_glass,last_login_at) VALUES(?,'local','breakglass',?,1,?)
		ON CONFLICT(issuer,subject) DO UPDATE SET last_login_at=excluded.last_login_at RETURNING id`, auth.NewID("usr"), glassName, store.Ts(now))
	if err != nil {
		return err
	}
	if err := s.signIn(w, id, methodGlass, glassTTL); err != nil {
		return err
	}
	e.TargetID = id
	s.audit(r, caller{Principal: &auth.Principal{ID: id, Display: glassName, AuthMethod: methodGlass}}, e)
	s.notify(notice{Event: "break_glass.login", SignIn: &signInNotice{User: glassName, IP: e.Details.IP}})
	return nil
}

// readPassword is counted as a guess before it runs, so parallel attempts cannot outrun the limit.
func readPassword(w http.ResponseWriter, r *http.Request, form bool) (string, error) {
	if form {
		r.Body = http.MaxBytesReader(w, r.Body, maxPasswordForm)
		return r.PostFormValue("password"), nil
	}
	var in struct {
		Password string `json:"password"`
	}
	err := decode(w, r, &in)
	return in.Password, err
}

// rightPassword checks one password at a time, because each check takes 64 MiB.
func (s *server) rightPassword(password string) bool {
	s.glass.Lock()
	defer s.glass.Unlock()
	return auth.VerifyPassword(s.cfg.BreakglassHash, password)
}
