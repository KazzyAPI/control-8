package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/redact"
)

const (
	maxStreamsPerPrincipal = 5
	streamWriteTimeout     = 10 * time.Second
)

// streams counts the open event streams (EVT-013).
type streams struct {
	mu    sync.Mutex
	of    map[string]int
	total int
}

func (c *streams) enter(id string, most int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.of[id] >= maxStreamsPerPrincipal || c.total >= most {
		return false
	}
	if c.of == nil {
		c.of = map[string]int{}
	}
	c.of[id]++
	c.total++
	return true
}

func (c *streams) leave(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total--
	if c.of[id]--; c.of[id] == 0 {
		delete(c.of, id)
	}
}

// publish hands an event to everybody who may see it. It is called after the commit.
func (s *server) publish(e events.Event) {
	if e.At.IsZero() {
		e.At = s.now()
	}
	s.bus.Publish(e)
}

// visible decides whether somebody receives an event, by the rules of the matching GET (AUTH-041). Roles are read again for each event
// (AUTH-042).
func (s *server) visible(who *auth.Principal, e events.Event) bool {
	p := s.as(who)
	switch e.Type {
	case "audit.created":
		if e.Namespace == "" {
			return p.Global()
		}
	case "target.status":
		return p.Anywhere()
	case "access_grant.updated":
		return p.seesGrant(e.Requester, approverSource{product: e.Product, group: e.Group})
	case "product_access_request.updated":
		return p.UserID == e.Requester || p.Global() || p.approves(e.Product, e.Group)
	case "product_membership.updated":
		return p.UserID == e.Requester || p.In("", e.Product) >= authz.Admin
	case "product.updated", "product.removed", "application.updated", "environment.updated":
		sees, err := s.seesProduct(p, e.Product)
		if err != nil {
			s.log.Error("event not delivered", "type", e.Type, "err", err)
		}
		return sees && err == nil
	}
	return p.In(e.Namespace, e.Product) > authz.None
}

// feed writes server-sent events to one client. After its first error it writes nothing more.
type feed struct {
	w   http.ResponseWriter
	ctl *http.ResponseController
	err error
}

func (f *feed) text(s string) {
	if f.err != nil {
		return
	}
	_ = f.ctl.SetWriteDeadline(time.Now().Add(streamWriteTimeout))
	if _, f.err = io.WriteString(f.w, s); f.err == nil {
		f.err = f.ctl.Flush()
	}
}

// event sends one event; one without an ID is not part of the replay (EVT-006).
func (f *feed) event(e events.Event) {
	b, err := json.Marshal(e)
	if err != nil {
		f.err = err
		return
	}
	id := ""
	if e.ID != 0 {
		id = fmt.Sprintf("id: %d\n", e.ID)
	}
	f.text(id + "event: " + e.Type + "\ndata: " + string(redact.JSON(b)) + "\n\n")
}

// reason is the payload of reset and session.ended.
type reason struct {
	Reason string `json:"reason"`
}

// lastEvent is where a client wants to resume: nil when it is new, and an unknown position, which resets it, when it cannot be read.
func lastEvent(r *http.Request) *uint64 {
	id := r.Header.Get("Last-Event-ID")
	if id == "" {
		id = r.URL.Query().Get("last_event_id")
	}
	if id == "" {
		return nil
	}
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		n = 0
	}
	return &n
}

// stream is GET /api/v1/events (EVT-010..015). The credentials are checked again on every heartbeat (EVT-014).
func (s *server) stream(w http.ResponseWriter, r *http.Request, p caller) error {
	if !s.open.enter(p.ID, s.cfg.EventsMaxConns) {
		return refuse(http.StatusTooManyRequests, "too_many_streams", "too many event streams")
	}
	defer s.open.leave(p.ID)
	q := r.URL.Query()
	namespace, types := q.Get("namespace"), strings.FieldsFunc(q.Get("types"), func(c rune) bool { return c == ',' })
	sub, replay, reset := s.bus.Subscribe(lastEvent(r))
	defer s.bus.Unsubscribe(sub)

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	out, who := &feed{w: w, ctl: http.NewResponseController(w)}, p.Principal
	out.text("retry: 3000\n\n")
	if reset {
		out.event(events.Event{Type: "reset", At: s.now(), Data: reason{"resume_unavailable"}})
	}
	send := func(e events.Event) {
		if (len(types) == 0 || slices.Contains(types, e.Type)) && (namespace == "" || e.Namespace == namespace) && s.visible(who, e) {
			out.event(e)
		}
	}
	for _, e := range replay {
		send(e)
	}
	beat, stop := s.tick(s.cfg.EventsHeartbeat)
	defer stop()
	for out.err == nil {
		select {
		case <-r.Context().Done():
			return nil
		case e, ok := <-sub.C:
			if !ok {
				return nil
			}
			send(e)
		case <-beat:
			now, err := auth.Authenticate(s.db, r.Header.Get("Authorization"), s.cookieValue(r, cookieName), s.now())
			if err != nil {
				out.event(events.Event{Type: "session.ended", At: s.now(), Data: reason{"unauthenticated"}})
				return nil
			}
			who = now
			out.text(": ping\n\n")
		}
	}
	return nil
}
