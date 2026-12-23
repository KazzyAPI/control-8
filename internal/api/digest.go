package api

import (
	"context"
	"errors"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/digest"
)

// WithDigest gives the digest poller what it does with a finding: publish it, record it, and off prod ask for the update (K8S-051). The
// caller runs the poller.
func WithDigest(p *digest.Poller) Option {
	return func(s *server) {
		p.Now, p.Changed, p.Request = s.now, s.republish, s.pollUpdate
		p.Audit = func(ns, id string, d audit.Details) {
			s.system(audit.Event{Namespace: ns, Action: "digest_poll.detected", TargetType: "stack", TargetID: id, Details: d})
		}
	}
}

// pollUpdate files an update that the digest poll found, as actor system. Prod only gets a report (D-46).
func (s *server) pollUpdate(stackID, workload, container, image string) error {
	const actor = "system"
	x, err := s.stackByID(stackID)
	if err != nil {
		return err
	}
	if x.Tier == prod || x.Desired == nil || x.Frozen || x.GitHash != nil {
		return errors.New("the stack takes no automatic updates")
	}
	v, d, err := s.imageRevision(context.Background(), x, imageChange{workload, container, image}, actor)
	e := x.entry("image_update.request", d)
	if err != nil {
		e.Outcome, e.Details.Reason = audit.Failed, asRefusal(err).Code
		s.system(e)
		return err
	}
	e.TargetType, e.TargetID = "revision", v.ID
	s.system(e)
	s.publishRevision(x, v)
	_, _, err = s.file(x, order{action: "apply", trigger: "digest_poll", revision: &v, reason: "digest poll", by: actor, approval: v.Policy.RequiresApproval}, s.system)
	return err
}
