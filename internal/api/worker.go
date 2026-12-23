package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/background"
	"github.com/KazzyAPI/control-8/internal/redact"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
	"github.com/KazzyAPI/control-8/internal/store"
)

const (
	// workTime is what a deployment gets on top of the time its rollout may take (D-26).
	workTime = 5 * time.Minute
	// maxOutput is how much of the output is kept: the end of it.
	maxOutput = 64 << 10
	// rolloutCheck is the safety tick of a rollout whose changes the informers report (K8S-063).
	rolloutCheck = 5 * time.Second
)

// The results of a rollout.
const (
	healthy        = "healthy"
	unwell         = "failed"
	rolledBack     = "rolled_back"
	rollbackFailed = "rollback_failed"
)

// stackLock is held by the deployment of a stack while it runs (DOM-001).
func (s *server) stackLock(id string) *sync.Mutex {
	m, _ := s.locks.LoadOrStore(id, &sync.Mutex{})
	return m.(*sync.Mutex)
}

// dispatch runs a queued deployment in the background. Only a panic or a database that does not answer leaves it running at the end.
func (s *server) dispatch(id string) {
	s.wg.Go(func() {
		background.Guard("deployment", func() { s.execute(id) })
		s.abandon("internal: the deployment ended early; the server log has the reason", `id=?`, id)
	})
}

// recoverDeployments fails what a stop of Control 8 interrupted, because nobody knows how far it came, and starts what was queued.
func (s *server) recoverDeployments() {
	s.abandon("interrupted: control 8 restarted", `true`)
	ids, err := store.Strings(s.db, `SELECT id FROM deployment WHERE status='queued' ORDER BY rowid`)
	if err != nil {
		s.log.Error("queued deployments not started", "err", err)
	}
	for _, id := range ids {
		s.dispatch(id)
	}
}

// abandon fails the running deployments that match a condition.
func (s *server) abandon(why, where string, args ...any) {
	now := store.Ts(s.now())
	ids, err := store.Strings(s.db, `UPDATE deployment SET status='failed',error=?,finished_at=?,updated_at=? WHERE status='running' AND `+where+` RETURNING id`, append([]any{why, now, now}, args...)...)
	if err != nil {
		s.log.Error("deployments not closed", "err", err)
	}
	for _, id := range ids {
		d, err := deploymentHeads.One(s.db, `WHERE d.id=?`, id)
		if err != nil {
			s.log.Error("deployment not recorded", "deployment", id, "err", err)
			continue
		}
		e := d.entry("deployment.run", audit.Details{Error: why})
		e.Outcome = audit.Failed
		s.system(e)
		s.publishDeployment(id)
	}
}

// run is one deployment while the worker carries it out.
type run struct {
	d Deployment
	x Stack
	// v is what it applies; a teardown has none.
	v Revision
	// was is the revision that a failed rollout goes back to; nil means that it stays as it is.
	was *Revision
	out strings.Builder
	// wrote means that the cluster may have changed.
	wrote bool
	// back is how a rollback ended, or "" without one.
	back string
}

// execute runs one queued deployment while it holds the lock of its stack.
func (s *server) execute(id string) {
	d, err := deployments.One(s.db, `WHERE d.id=?`, id)
	if err != nil {
		s.log.Error("deployment not started", "deployment", id, "err", err)
		return
	}
	mu := s.stackLock(d.StackID)
	mu.Lock()
	defer mu.Unlock()
	now := store.Ts(s.now())
	if s.write("deployment", `UPDATE deployment SET status='running',started_at=?,updated_at=? WHERE id=? AND status='queued'`, now, now, id) == 0 {
		return
	}
	j := &run{d: d}
	err = s.prepare(j)
	if err == nil {
		s.publishDeployment(id)
		err = s.carryOut(j)
	}
	s.finish(j, err)
}

// prepare reads everything the deployment needs before anything is written. A revision without objects is refused: applying nothing and
// then pruning would delete the whole stack.
func (s *server) prepare(j *run) (err error) {
	if j.x, err = s.stackByID(j.d.StackID); err != nil {
		return err
	}
	why, err := s.stillAllowed(j.d, j.x)
	if err != nil {
		return err
	}
	if why != "" {
		return &rt.Error{Code: why}
	}
	if j.d.Action == "teardown" {
		return nil
	}
	if j.d.Revision == nil {
		return &rt.Error{Code: "invalid_manifests", Detail: "the deployment has no revision"}
	}
	if j.v, err = s.revision(j.x.ID, *j.d.Revision); err != nil {
		return err
	}
	if len(j.v.Rendered) == 0 {
		return &rt.Error{Code: "invalid_manifests", Detail: "the revision has no objects"}
	}
	if j.v.Profile != managedRollout || j.x.Desired == nil || *j.x.Desired == j.v.Number {
		return nil
	}
	if j.was, err = s.desired(j.x); err == nil && len(j.was.Rendered) == 0 {
		return &rt.Error{Code: "invalid_manifests", Detail: "the revision to roll back to has no objects"}
	}
	return err
}

func (x Stack) plan(v Revision) rt.Plan {
	return rt.Plan{Stack: rt.Stack{ID: x.ID, Namespace: x.place()}, Objects: v.Rendered}
}

func (s *server) driver(target string) (rt.Driver, error) {
	if s.drivers == nil {
		return nil, &rt.Error{Code: "target_unreachable", Detail: "no driver for target"}
	}
	drv, err := s.drivers(target)
	if err != nil {
		return nil, &rt.Error{Code: "target_unreachable", Detail: err.Error()}
	}
	return drv, nil
}

// carryOut tears the stack down, or checks, applies, waits for and prunes to the revision (08).
func (s *server) carryOut(j *run) error {
	drv, err := s.driver(j.x.Target)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(j.v.Timeout)*time.Second+workTime)
	defer cancel()
	plan := j.x.plan(j.v)
	if j.d.Action == "teardown" {
		j.wrote = true
		out, err := drv.Teardown(ctx, plan.Stack)
		j.out.WriteString(out)
		return err
	}
	if err := s.recheck(ctx, j.d, j.x, j.v); err != nil {
		return err
	}
	if j.x.Adopt && j.x.Desired == nil {
		if adopted, err := s.adopt(ctx, drv, j, plan); adopted || err != nil {
			return err
		}
	}
	if err := drv.Precheck(ctx, plan); err != nil {
		return err
	}
	j.wrote = true
	ro := Rollout{State: "pending", Timeout: j.v.Timeout, Workloads: []k8s.WorkloadHealth{}}
	s.setRollout(j.d.ID, ro)
	out, err := drv.Apply(ctx, plan)
	j.out.WriteString(out)
	if err != nil {
		return err
	}
	if err := s.await(ctx, drv, j, ro); err != nil {
		return err
	}
	pruned, err := drv.Prune(ctx, plan)
	j.out.WriteString(pruned)
	return err
}

// adopt takes over what already runs. Only the first deployment of a stack may do that (D-171).
func (s *server) adopt(ctx context.Context, drv rt.Driver, j *run, plan rt.Plan) (bool, error) {
	out, adopted, err := drv.Adopt(ctx, plan)
	j.out.WriteString(out)
	if !adopted && err == nil {
		return false, nil
	}
	j.wrote = out != ""
	e := j.d.entry("stack.adopt", audit.Details{})
	if err != nil {
		e.Outcome = audit.Failed
	}
	s.system(e)
	return adopted, err
}

// setRollout stores the progress of a rollout; the caller publishes it.
func (s *server) setRollout(id string, ro Rollout) {
	s.write("rollout", `UPDATE deployment SET rollout=? WHERE id=?`, store.JSON(ro), id)
}

// await waits for the rollout of the applied revision and records how it ended. An unhealthy one goes back to the revision before, where
// there is one (K8S-053). Without informers there is nothing to look at.
func (s *server) await(ctx context.Context, drv rt.Driver, j *run, ro Rollout) error {
	if s.inv == nil {
		return nil
	}
	ro.State = "waiting"
	ill, err := s.settle(ctx, j, j.v, &ro)
	e := j.d.entry("rollout.healthy", audit.Details{Revision: j.v.Number})
	result := healthy
	if err != nil {
		result = unwell
		e.Action, e.Outcome, e.Details.Error, e.Details.Workload, e.Details.Reason = "rollout.failed", audit.Failed, err.Code, ill.Kind+"/"+ill.Name, ill.Reason
	}
	ro.State, ro.Result = "done", &result
	if err != nil && j.was != nil {
		ro.State, ro.Result = "rolling_back", nil
	}
	s.setRollout(j.d.ID, ro)
	s.system(e)
	if err == nil {
		return nil
	}
	if j.was != nil {
		s.rollBack(drv, j, ro)
	}
	return err
}

// rollBack applies the previous revision again, waits for it as long as for the failed one, and prunes to it (K8S-054). It has a time
// limit of its own, because the failed rollout may have used all of the first one.
func (s *server) rollBack(drv rt.Driver, j *run, ro Rollout) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(j.v.Timeout)*time.Second+workTime)
	defer cancel()
	to, plan := *j.was, j.x.plan(*j.was)
	to.Timeout = j.v.Timeout
	fmt.Fprintf(&j.out, "\n-- rollback to revision %d --\n", to.Number)
	out, err := drv.Apply(ctx, plan)
	j.out.WriteString(out)
	ro.RolledBackTo = &to.Number
	if err == nil {
		if _, ill := s.settle(ctx, j, to, &ro); ill != nil {
			err = ill
		}
	}
	j.back = rolledBack
	e := j.d.entry("rollout.rollback", audit.Details{RolledBackTo: to.Number})
	if err != nil {
		s.log.Warn("rollback failed", "deployment", j.d.ID, "err", redact.Scrub(err.Error(), redact.Values(to.Rendered)))
		j.back, e.Outcome = rollbackFailed, audit.Failed
	} else {
		pruned, err := drv.Prune(ctx, plan)
		j.out.WriteString(pruned)
		if err != nil {
			fmt.Fprintf(&j.out, "prune: %v\n", err)
		}
	}
	e.Details.Result = j.back
	ro.State, ro.Result = "done", &j.back
	s.setRollout(j.d.ID, ro)
	s.system(e)
}

// settle waits until the workloads of a revision are healthy. It gives up when one cannot recover or when the time is up, and returns
// that workload with the reason. It looks on every change that the informers report, and on a safety tick (K8S-063). Progress is stored
// each time and published at most once a second (EVT-005).
func (s *server) settle(ctx context.Context, j *run, v Revision, ro *Rollout) (k8s.WorkloadHealth, *rt.Error) {
	start := s.now()
	deadline := start.Add(time.Duration(v.Timeout) * time.Second)
	changed, cancel := s.inv.Subscribe(j.x.ID)
	defer cancel()
	tick, stop := s.tick(rolloutCheck)
	defer stop()
	last := ""
	for {
		var seen []rt.Object
		if c := s.inv.Cache(j.x.Target); c != nil {
			seen = c.Objects(j.x.ID)
		}
		h := k8s.Health(v.Rendered, seen, v.Number, start, s.now())
		ro.Workloads = append([]k8s.WorkloadHealth{}, h.Workloads...)
		if now := encode(ro); now != last {
			last = now
			s.setRollout(j.d.ID, *ro)
			s.progress.Do(j.d.ID, func() { s.publishDeployment(j.d.ID) })
		}
		switch {
		case h.Healthy:
			return k8s.WorkloadHealth{}, nil
		case h.Failed != nil:
			return *h.Failed, &rt.Error{Code: "rollout_unhealthy", Detail: h.Failed.String()}
		case !s.now().Before(deadline) || ctx.Err() != nil:
			ill := firstIll(h.Workloads)
			return ill, &rt.Error{Code: "rollout_timeout", Detail: fmt.Sprintf("not healthy after %ds: %s", v.Timeout, ill)}
		}
		select {
		case <-changed:
		case <-tick:
		case <-ctx.Done():
		}
	}
}

func firstIll(all []k8s.WorkloadHealth) k8s.WorkloadHealth {
	for _, w := range all {
		if !w.Healthy {
			return w
		}
	}
	return k8s.WorkloadHealth{}
}

// outcome is what a deployment shows about an error: its code, and a text without the secrets of the manifests, which Kubernetes may
// quote back.
func (s *server) outcome(j *run, err error) (code, text string) {
	var known *rt.Error
	var no *refusal
	switch {
	case errors.As(err, &known):
	case errors.As(err, &no):
		known = &rt.Error{Code: no.Code, Detail: no.Detail}
	default:
		s.log.Error("deployment failed", "deployment", j.d.ID, "err", redact.Scrub(err.Error(), j.secrets()))
		return "internal", redact.Scrub(err.Error(), j.secrets())
	}
	if known.Detail == "" {
		return known.Code, known.Code
	}
	return known.Code, known.Code + ": " + redact.Scrub(known.Detail, j.secrets())
}

// secrets are the hidden values of the revisions that the run touched.
func (j *run) secrets() []string {
	out := redact.Values(j.v.Rendered)
	if j.was != nil {
		out = append(out, redact.Values(j.was.Rendered)...)
	}
	return out
}

// finish stores how a deployment and its stack ended, in one transaction, and tells everybody.
func (s *server) finish(j *run, err error) {
	out := redact.Scrub(j.out.String(), j.secrets())
	out = out[max(0, len(out)-maxOutput):]
	e := j.d.entry("deployment.run", audit.Details{Rollback: j.back})
	status := succeeded
	var text *string
	if err != nil {
		code, why := s.outcome(j, err)
		status, text, e.Outcome, e.Details.Error = unwell, &why, audit.Failed, code
	}
	now := store.Ts(s.now())
	if err := store.Tx(s.db, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE deployment SET status=?,finished_at=?,output=?,error=?,updated_at=? WHERE id=?`, status, now, out, text, now, j.d.ID); err != nil {
			return err
		}
		return j.settleStack(tx, err == nil, now)
	}); err != nil {
		s.log.Error("deployment result not stored", "deployment", j.d.ID, "status", status, "err", err)
		return
	}
	s.system(e)
	s.publishDeployment(j.d.ID)
	if s.inv != nil {
		s.inv.Enqueue(j.d.StackID)
	}
	x, err := s.stackByID(j.d.StackID)
	if err != nil {
		s.log.Error("stack not published", "stack", j.d.StackID, "err", err)
		return
	}
	if status == succeeded || x.State != j.x.State || j.back != "" {
		s.publishStack(x)
	}
	note := x.entry("stack.rollout_frozen", audit.Details{Deployment: j.d.ID})
	if j.x.Frozen && !x.Frozen {
		note.Action = "stack.rollout_unfrozen"
	}
	if j.x.Frozen != x.Frozen {
		s.system(note)
	}
}

// settleStack brings the stack in line with the end of its deployment. After a rollback the desired revision is still the old one
// (K8S-055), and an apply that failed half way leaves the cluster as it is (08).
func (j *run) settleStack(tx *sql.Tx, ok bool, now string) error {
	var err error
	switch id := j.d.StackID; {
	case ok && j.d.Action == "teardown":
		_, err = tx.Exec(`UPDATE stack SET state='removed',updated_at=? WHERE id=?`, now, id)
	case ok:
		_, err = tx.Exec(`UPDATE stack SET state='active',desired_revision=?,safety_profile=?,rollout_frozen=0,updated_at=? WHERE id=?`, j.v.Number, j.v.Profile, now, id)
	case j.back == rolledBack:
		_, err = tx.Exec(`UPDATE stack SET state='active',updated_at=? WHERE id=?`, now, id)
	case j.back == rollbackFailed:
		_, err = tx.Exec(`UPDATE stack SET state='failed',rollout_frozen=1,updated_at=? WHERE id=?`, now, id)
	case j.wrote && j.d.Action == "apply":
		_, err = tx.Exec(`UPDATE stack SET state='failed',updated_at=? WHERE id=?`, now, id)
	}
	return err
}
