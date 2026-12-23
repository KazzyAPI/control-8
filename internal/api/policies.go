package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/KazzyAPI/control-8/internal/audit"
	"github.com/KazzyAPI/control-8/internal/auth"
	"github.com/KazzyAPI/control-8/internal/authz"
	"github.com/KazzyAPI/control-8/internal/policy"
	"github.com/KazzyAPI/control-8/internal/scan"
	"github.com/KazzyAPI/control-8/internal/store"
)

const globalPolicy = "pol_global"

// The safety profiles of a revision. Parachute is for Docker only.
const (
	managedRollout = "managed_rollout"
	asIs           = "as_is"
	parachute      = "parachute"
)

var profiles = []string{managedRollout, asIs, parachute}

// encode is v as JSON text, for comparing and hashing. It is only used on values that came from JSON, which always encode.
func encode(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// ownRules are the rules a namespace adds to the global ones, or nil when it has none.
func (s *server) ownRules(namespace string) (*policy.Rules, error) {
	var own policy.Rules
	err := s.db.QueryRow(`SELECT rules FROM policy WHERE namespace_id=?`, namespace).Scan(store.JSON(&own))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &own, err
}

func (s *server) globalRules() (rules policy.Rules, err error) {
	return rules, s.db.QueryRow(`SELECT rules FROM policy WHERE id=?`, globalPolicy).Scan(store.JSON(&rules))
}

// rules are the effective rules of a namespace (05). When they cannot be read there is an error, never a laxer answer.
func (s *server) rules(namespace string) (policy.Rules, error) {
	global, err := s.globalRules()
	if err != nil {
		return global, err
	}
	own, err := s.ownRules(namespace)
	if err != nil {
		return global, err
	}
	return policy.Merge(global, own), nil
}

// checkRules says what is wrong with a rules document, or "".
func checkRules(r policy.Rules) string {
	for _, p := range r.AllowedSafetyProfiles {
		if !slices.Contains(profiles, p) {
			return "unknown safety profile " + p
		}
	}
	for _, g := range r.AllowedK8sNamespaces {
		if i := strings.Index(g, "*"); g == "" || i >= 0 && i != len(g)-1 {
			return "allowed_k8s_namespaces entries are names or prefix* globs"
		}
	}
	for _, b := range r.AllowedBindPrefixes {
		if !strings.HasPrefix(b, "/") {
			return "allowed_bind_prefixes must be absolute paths"
		}
	}
	if !slices.Contains(scan.Severities, r.BlockSeverity) {
		return "block_severity must be one of " + strings.Join(scan.Severities, ", ")
	}
	return ""
}

func (s *server) getGlobalPolicy(w http.ResponseWriter, _ *http.Request, p caller) error {
	member, err := s.hasAccess(p)
	if err != nil {
		return err
	}
	if !member {
		return forbid("forbidden", "no role in Control 8")
	}
	rules, err := s.globalRules()
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, rules.Norm())
}

// policyUpdated is the audit entry of a change, with the rules before and after (05).
func policyUpdated(namespace, target string, before, after policy.Rules) audit.Event {
	return audit.Event{Namespace: namespace, Action: "policy.update", TargetType: "policy", TargetID: target,
		Details: audit.Details{Old: json.RawMessage(encode(before)), New: json.RawMessage(encode(after))}}
}

func (s *server) putGlobalPolicy(w http.ResponseWriter, r *http.Request, p caller) error {
	if err := p.Need(authz.GlobalAdmin, "", ""); err != nil {
		return denied(err, audit.Event{Action: "policy.update"})
	}
	var in policy.Rules
	if err := decode(w, r, &in); err != nil {
		return err
	}
	in = in.Norm()
	if wrong := checkRules(in); wrong != "" {
		return bad("policy_invalid", wrong)
	}
	before, err := s.globalRules()
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE policy SET rules=?,updated_by=?,updated_at=? WHERE id=?`, store.JSON(in), p.ID, store.Ts(s.now()), globalPolicy); err != nil {
		return err
	}
	s.audit(r, p, policyUpdated("", globalPolicy, before.Norm(), in))
	return writeJSON(w, http.StatusOK, in)
}

func (s *server) getNamespacePolicy(w http.ResponseWriter, r *http.Request, p caller) error {
	n, err := s.namespace(r, p, authz.Viewer, "policy.get")
	if err != nil {
		return err
	}
	own, err := s.ownRules(n.ID)
	if err != nil {
		return err
	}
	if own == nil {
		own = &policy.Rules{}
	}
	return writeJSON(w, http.StatusOK, own.Norm())
}

// putNamespacePolicy stores rules that may narrow the global ones and never widen them.
func (s *server) putNamespacePolicy(w http.ResponseWriter, r *http.Request, p caller) error {
	n, err := s.namespace(r, p, authz.Admin, "policy.update")
	if err != nil {
		return err
	}
	var in policy.Rules
	if err := decode(w, r, &in); err != nil {
		return err
	}
	in = in.Norm()
	global, err := s.globalRules()
	if err != nil {
		return err
	}
	wrong := checkRules(in)
	if wrong == "" {
		wrong = policy.Validate(global, in)
	}
	if wrong != "" {
		return bad("policy_invalid", wrong)
	}
	before, err := s.ownRules(n.ID)
	if err != nil {
		return err
	}
	if before == nil {
		before = &policy.Rules{}
	}
	now := store.Ts(s.now())
	if _, err := s.db.Exec(`INSERT INTO policy(id,scope,namespace_id,rules,updated_by,created_at,updated_at) VALUES(?,'namespace',?,?,?,?,?)
		ON CONFLICT(namespace_id) DO UPDATE SET rules=excluded.rules,updated_by=excluded.updated_by,updated_at=excluded.updated_at`,
		auth.NewID("pol"), n.ID, store.JSON(in), p.ID, now, now); err != nil {
		return err
	}
	s.audit(r, p, policyUpdated(n.Slug, n.ID, before.Norm(), in))
	return writeJSON(w, http.StatusOK, in)
}

func (s *server) getEffectivePolicy(w http.ResponseWriter, r *http.Request, p caller) error {
	n, err := s.namespace(r, p, authz.Viewer, "policy.effective")
	if err != nil {
		return err
	}
	rules, err := s.rules(n.ID)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, rules)
}
