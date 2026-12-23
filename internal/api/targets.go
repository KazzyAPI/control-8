package api

import (
	"net/http"

	"github.com/KazzyAPI/control-8/internal/events"
	"github.com/KazzyAPI/control-8/internal/targets"
)

func (s *server) publishTarget(t targets.Target) {
	s.publish(events.Event{Type: "target.status", Data: t})
}

// seesTargets needs any role anywhere (D-49).
func seesTargets(p caller) error {
	if !p.Anywhere() {
		return forbid("forbidden", "no role in any namespace")
	}
	return nil
}

func (s *server) listTargets(w http.ResponseWriter, _ *http.Request, p caller) error {
	if err := seesTargets(p); err != nil {
		return err
	}
	all := []targets.Target{}
	if s.targets != nil {
		all = s.targets.List()
	}
	return writeJSON(w, http.StatusOK, Items[targets.Target]{all})
}

func (s *server) getTarget(w http.ResponseWriter, r *http.Request, p caller) error {
	if err := seesTargets(p); err != nil {
		return err
	}
	if s.targets != nil {
		if t, ok := s.targets.Get(r.PathValue("target")); ok {
			return writeJSON(w, http.StatusOK, t)
		}
	}
	return noSuch("target")
}

// reachable reports whether the target answered its last check. Without a checker nothing says otherwise.
func (s *server) reachable(target string) bool {
	if s.targets == nil {
		return true
	}
	t, ok := s.targets.Get(target)
	return ok && t.Reachable
}
