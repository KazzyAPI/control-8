package api

import (
	"net/http"
	"strconv"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
)

const (
	// maxStrangers is how many audit entries of one kind the requests of people who are not signed in may add per window. The server
	// log has all of them; without a limit anybody could fill the database.
	maxStrangers    = 100
	strangersWindow = 15 * time.Minute
)

// audit records what a request did, by whom, and publishes the entry (DOM-009).
func (s *server) audit(r *http.Request, p caller, e audit.Event) {
	e.RequestID = r.Header.Get(requestIDHeader)
	if p.Principal != nil {
		e.ActorType, e.ActorID, e.ActorDisplay, e.AuthMethod = "user", p.ID, p.Display, p.AuthMethod
		if p.IsToken() {
			e.ActorType = "token"
		}
	}
	s.system(e)
}

// system records something Control 8 did by itself.
func (s *server) system(e audit.Event) {
	rec, err := audit.Insert(s.db, e)
	if err != nil {
		s.log.Error("audit entry not stored", "action", e.Action, "target", e.TargetID, "outcome", e.Outcome, "err", err)
		return
	}
	s.publish(events.Event{Type: "audit.created", Namespace: e.Namespace, Data: rec})
}

// stranger records a refusal of somebody without an account here, up to maxStrangers of a kind. p is the zero value unless another
// party vouched for who they are.
func (s *server) stranger(r *http.Request, p caller, e audit.Event) {
	s.log.Warn("stranger refused", "request_id", r.Header.Get(requestIDHeader), "action", e.Action, "reason", e.Details.Reason, "ip", e.Details.IP)
	if s.strangers.take(e.Action+" "+e.Outcome+" "+e.Details.Reason, maxStrangers, s.now()) {
		s.audit(r, p, e)
	}
}

// queryAudit is the audit log, newest first. A role on a namespace shows its entries; the ones without a namespace are for global
// admins.
func (s *server) queryAudit(w http.ResponseWriter, r *http.Request, p caller) error {
	win, err := page(r)
	if err != nil {
		return err
	}
	before, err := win.number(newestFirst)
	if err != nil {
		return err
	}
	q := r.URL.Query()
	namespaces, err := s.auditScope(p, q.Get("namespace"))
	if err != nil {
		return denied(err, audit.Event{Namespace: q.Get("namespace"), Action: "audit.query"})
	}
	rows, err := audit.Records.All(s.db, `WHERE id<?1 AND (?2 IS NULL OR namespace_id IN (SELECT value FROM json_each(?2)))
		AND (?3='' OR action=?3) AND (?4='' OR target_id=?4) AND (?5='' OR actor_id=?5) AND (?6='' OR json_extract(details,'$.grant_id')=?6)
		AND (?7='' OR at>=?7) AND (?8='' OR at<=?8) AND (?9='' OR json_extract(details,'$.product')=?9) ORDER BY id DESC LIMIT ?10`, before, namespaces, q.Get("action"), q.Get("target_id"),
		q.Get("actor_id"), q.Get("grant_id"), q.Get("since"), q.Get("until"), q.Get("product"),
		win.limit+1)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, pageOf(rows, win, func(e audit.Record) string { return strconv.FormatInt(e.ID, 10) }, every))
}

// auditScope is the JSON list of the namespaces whose entries the caller may see, or nil for all of them.
func (s *server) auditScope(p caller, namespace string) (*string, error) {
	if namespace != "" {
		list := encode([]string{namespace})
		return &list, p.Need(authz.Viewer, namespace, "")
	}
	if p.Global() {
		return nil, nil
	}
	mine, err := s.myNamespaces(p)
	if err == nil && len(mine) == 0 {
		err = authz.ErrNotFound
	}
	list := encode(mine)
	return &list, err
}
