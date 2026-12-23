// Package targets parses C8_TARGETS, syncs it into the DB and checks reachability (K8S-001..003, D-49).
package targets

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/config"
	"github.com/KazzyAPI/control-8/internal/slug"
	"github.com/KazzyAPI/control-8/internal/store"
)

// ErrInUse is the target_in_use startup failure, after which the process exits with 2.
var ErrInUse = errors.New("target_in_use")

// KubeRef says where the credentials of a cluster are, never what they are (K8S-001).
type KubeRef struct {
	KubeAuth       string `json:"kube_auth"`
	KubeconfigEnv  string `json:"kubeconfig_env"`
	KubeconfigPath string `json:"kubeconfig_path"`
	KubeContext    string `json:"kube_context"`
}

// Spec is one C8_TARGETS entry. Sync fills in the ID.
type Spec struct {
	ID   string `json:"-"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	Tier string `json:"environment_tier"`
	KubeRef
}

// Parse validates the list. An error names C8_TARGETS and the entry.
func Parse(raw []json.RawMessage) ([]Spec, error) {
	var out []Spec
	for i, r := range raw {
		var s Spec
		d := json.NewDecoder(bytes.NewReader(r))
		d.DisallowUnknownFields()
		msg := ""
		switch {
		case d.Decode(&s) != nil:
			msg = "invalid JSON object"
		case slices.ContainsFunc(out, func(o Spec) bool { return o.Name == s.Name }):
			msg = "duplicate name"
		default:
			msg = s.problem()
		}
		if msg != "" {
			return nil, &config.Error{Var: "C8_TARGETS", Msg: fmt.Sprintf("entry %d: %s", i, msg)}
		}
		out = append(out, s)
	}
	return out, nil
}

// problem says what is wrong with one entry; "" means nothing is.
func (s Spec) problem() string {
	switch {
	case !slug.Valid(s.Name):
		return "name must be a slug"
	case s.Kind == "docker":
		return "runtime_not_enabled"
	case s.Kind != "kubernetes":
		return "kind must be kubernetes"
	case s.Tier != "prod" && s.Tier != "non-prod":
		return "environment_tier must be prod|non-prod"
	case s.KubeAuth == "in_cluster" && (s.KubeconfigEnv != "" || s.KubeconfigPath != ""):
		return "in_cluster takes no kubeconfig reference"
	case s.KubeAuth == "kubeconfig" && (s.KubeconfigEnv == "") == (s.KubeconfigPath == ""):
		return "kubeconfig needs exactly one of kubeconfig_env, kubeconfig_path"
	case s.KubeAuth != "in_cluster" && s.KubeAuth != "kubeconfig":
		return "kube_auth must be in_cluster|kubeconfig"
	}
	return ""
}

type stored struct{ name, id, tier string }

// Sync makes the target table match the configuration, fills in each Spec.ID and audits what changed (K8S-002). A target that still has
// stacks cannot be removed: Sync then fails with ErrInUse before it changes anything (DOM-011).
func Sync(db *sql.DB, specs []Spec) error {
	have, err := store.List(db, func(r store.Row) (t stored, err error) {
		return t, r.Scan(&t.name, &t.id, &t.tier)
	}, `SELECT name,id,environment_tier FROM target ORDER BY name`)
	if err != nil {
		return err
	}
	var d audit.Details
	for _, t := range have {
		if slices.ContainsFunc(specs, func(s Spec) bool { return s.Name == t.name }) {
			continue
		}
		n, err := store.Value[int](db, `SELECT count(*) FROM stack WHERE target_id=? AND state!='removed'`, t.id)
		if err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: target %q still has %d stack(s)", ErrInUse, t.name, n)
		}
		d.Removed = append(d.Removed, t.name)
	}
	return store.Tx(db, func(tx *sql.Tx) error {
		for i := range specs {
			if err := specs[i].save(tx, have, &d); err != nil {
				return err
			}
		}
		for _, n := range d.Removed {
			if _, err := tx.Exec(`DELETE FROM target WHERE name=?`, n); err != nil {
				return err
			}
		}
		if len(d.Added)+len(d.Removed)+len(d.TierChanged) == 0 {
			return nil
		}
		_, err := audit.Insert(tx, audit.Event{Action: "target.config_sync", TargetType: "target", Details: d})
		return err
	})
}

// save inserts or updates one target and notes in d what that changed.
func (s *Spec) save(tx *sql.Tx, have []stored, d *audit.Details) error {
	cfg, err := json.Marshal(s.KubeRef)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(have, func(t stored) bool { return t.name == s.Name })
	if i < 0 {
		s.ID = auth.NewID("tgt")
		d.Added = append(d.Added, s.Name)
		_, err = tx.Exec(`INSERT INTO target(id,name,kind,environment_tier,config) VALUES(?,?,?,?,?)`, s.ID, s.Name, s.Kind, s.Tier, string(cfg))
		return err
	}
	s.ID = have[i].id
	if have[i].tier != s.Tier {
		d.TierChanged = append(d.TierChanged, audit.TierChange{Name: s.Name, From: have[i].tier, To: s.Tier})
	}
	_, err = tx.Exec(`UPDATE target SET kind=?,environment_tier=?,config=? WHERE name=?`, s.Kind, s.Tier, string(cfg), s.Name)
	return err
}
