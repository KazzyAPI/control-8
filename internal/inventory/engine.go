package inventory

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/background"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	"github.com/KazzyAPI/control-8/internal/store"
)

// observable selects the stacks that have something in the cluster to look at.
const observable = `st.runtime='kubernetes' AND st.state IN ('active','failed')`

// Engine recomputes a stack from the informer caches shortly after a change and stores its services, drift and health (K8S-061).
type Engine struct {
	DB       *sql.DB
	Debounce time.Duration
	// Changed is called after the state of a stack was stored, and only when it is different.
	Changed func(stackID string)

	mu      sync.Mutex
	stopped bool
	// caches is by target name; the other maps are by stack id. last is the state that was stored last, subs the rollouts that wait
	// for a change (K8S-063).
	caches map[string]rt.Cache
	timers map[string]*time.Timer
	last   map[string]string
	subs   map[string][]chan struct{}
}

// New returns an engine without caches.
func New(db *sql.DB, debounce time.Duration) *Engine {
	return &Engine{DB: db, Debounce: debounce, caches: map[string]rt.Cache{}, timers: map[string]*time.Timer{}, last: map[string]string{}, subs: map[string][]chan struct{}{}}
}

// SetCache installs the cache of a target; nil removes it.
func (e *Engine) SetCache(target string, c rt.Cache) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if c == nil {
		delete(e.caches, target)
	} else {
		e.caches[target] = c
	}
}

// Cache returns the informer cache of a target, or nil while it is not watched.
func (e *Engine) Cache(target string) rt.Cache {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.caches[target]
}

// Enqueue schedules a recompute of the stack; calls within the debounce time become one. Rollouts are woken at once, because they judge
// health themselves (K8S-063).
func (e *Engine) Enqueue(stackID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, c := range e.subs[stackID] {
		select {
		case c <- struct{}{}:
		default:
		}
	}
	if e.stopped || e.timers[stackID] != nil {
		return
	}
	e.timers[stackID] = time.AfterFunc(e.Debounce, func() {
		e.mu.Lock()
		delete(e.timers, stackID)
		stopped := e.stopped
		e.mu.Unlock()
		if !stopped {
			background.Guard("inventory", func() { e.Recompute(stackID) })
		}
	})
}

// Subscribe returns a channel that is poked on every change of the stack, and the function that ends it.
func (e *Engine) Subscribe(stackID string) (<-chan struct{}, func()) {
	c := make(chan struct{}, 1)
	e.mu.Lock()
	defer e.mu.Unlock()
	e.subs[stackID] = append(e.subs[stackID], c)
	return c, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.subs[stackID] = slices.DeleteFunc(e.subs[stackID], func(x chan struct{}) bool { return x == c })
		if len(e.subs[stackID]) == 0 {
			delete(e.subs, stackID)
		}
	}
}

// Stop cancels the recomputes that are still waiting.
func (e *Engine) Stop() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopped = true
	for _, t := range e.timers {
		t.Stop()
	}
}

// EnqueueTarget recomputes every stack of a target, after its informers started.
func (e *Engine) EnqueueTarget(target string) {
	ids, err := store.Strings(e.DB, `SELECT st.id FROM stack st JOIN target t ON t.id=st.target_id WHERE t.name=? AND `+observable, target)
	if err != nil {
		slog.Error("inventory: stacks of a target could not be read", "target", target, "err", err)
	}
	for _, id := range ids {
		e.Enqueue(id)
	}
}

// MarkUnknown gives the stacks of a target that is out of reach the health unknown; their last services and drift stay (K8S-065).
func (e *Engine) MarkUnknown(target string) {
	ids, err := store.Strings(e.DB, `UPDATE stack SET health='unknown' WHERE health!='unknown' AND runtime='kubernetes'
		AND target_id=(SELECT id FROM target WHERE name=?) RETURNING id`, target)
	if err != nil {
		slog.Error("inventory: stacks could not be marked unknown", "target", target, "err", err)
	}
	for _, id := range ids {
		e.mu.Lock()
		delete(e.last, id)
		e.mu.Unlock()
		e.changed(id)
	}
}

func (e *Engine) changed(id string) {
	if e.Changed != nil {
		e.Changed(id)
	}
}

// Recompute works out the state of one stack from the cache and stores it. A stack that has nothing to observe, or whose target is not
// watched, keeps what is stored, and is stored again when it can be observed next.
func (e *Engine) Recompute(stackID string) {
	in, err := e.input(stackID)
	if errors.Is(err, sql.ErrNoRows) {
		e.mu.Lock()
		delete(e.last, stackID)
		e.mu.Unlock()
		return
	}
	var res Result
	var state []byte
	if err == nil {
		res = Compute(in)
		state, err = json.Marshal(res)
	}
	if err != nil {
		slog.Error("inventory: a stack could not be read", "stack", stackID, "err", err)
		return
	}
	e.mu.Lock()
	same := e.last[stackID] == string(state)
	e.mu.Unlock()
	now := store.Ts(time.Now())
	if same {
		_, err = e.DB.Exec(`UPDATE stack SET observed_at=? WHERE id=?`, now, stackID)
	} else {
		err = e.write(stackID, res, now)
	}
	if err != nil {
		slog.Error("inventory: a stack could not be stored", "stack", stackID, "err", err)
		return
	}
	if !same {
		e.mu.Lock()
		e.last[stackID] = string(state)
		e.mu.Unlock()
		e.changed(stackID)
	}
}

// input reads the desired revision of a stack and its cached objects; sql.ErrNoRows means there is nothing to compute.
func (e *Engine) input(stackID string) (Input, error) {
	var in Input
	var target, inventory, rendered, databases string
	err := e.DB.QueryRow(`SELECT t.name, st.desired_revision, st.rollout_frozen, r.inventory, r.rendered, r.database_services,
		EXISTS(SELECT 1 FROM deployment d WHERE d.stack_id=st.id AND d.status IN ('queued','running'))
		FROM stack st JOIN target t ON t.id=st.target_id JOIN revision r ON r.stack_id=st.id AND r.number=st.desired_revision
		WHERE st.id=? AND `+observable, stackID).Scan(&target, &in.Revision, &in.Frozen, &inventory, &rendered, &databases, &in.Progressing)
	if err != nil {
		return in, err
	}
	c := e.Cache(target)
	if c == nil {
		return in, sql.ErrNoRows
	}
	in.Cached = c.Objects(stackID)
	return in, errors.Join(json.Unmarshal([]byte(inventory), &in.Inventory), json.Unmarshal([]byte(rendered), &in.Rendered),
		json.Unmarshal([]byte(databases), &in.Databases))
}

func (e *Engine) write(id string, r Result, now string) error {
	drift, err := json.Marshal(r.Drift)
	if err != nil {
		return err
	}
	return store.Tx(e.DB, func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM service WHERE stack_id=?`, id); err != nil {
			return err
		}
		for _, s := range r.Services {
			containers, err := json.Marshal(s.Containers)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO service(id,stack_id,name,kind,desired_replicas,ready_replicas,image_ref,image_id,state,health,is_database,containers,observed_at)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`, auth.NewID("svc"), id, s.Name, s.Kind, s.Desired, s.Ready, s.ImageRef, s.ImageID, s.State, s.Health, s.IsDatabase, string(containers), now); err != nil {
				return err
			}
		}
		_, err := tx.Exec(`UPDATE stack SET drift=?,health=?,observed_at=? WHERE id=?`, string(drift), r.Health, now, id)
		return err
	})
}
