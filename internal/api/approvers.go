package api

import (
	"slices"

	"github.com/KazzyAPI/control-8/internal/audit"
)

// requested is the status of an access request or a grant that waits for a decision.
const requested = "requested"

// approverSource says who can decide a request: the owners of a product and the members of a group (MEM-007). alone means that nobody
// but the requester could, so a global_admin does (MEM-008).
type approverSource struct {
	product, group string
	alone          bool
}

// nobodyElse is the SQL condition for approverSource.alone. The query needs the product as pr; requester and group are expressions.
func nobodyElse(requester, group string) string {
	return `NOT EXISTS (SELECT 1 FROM "user" u WHERE u.id!=` + requester + ` AND u.is_break_glass=0 AND (
		u.id IN (SELECT o.user_id FROM product_owner o WHERE o.product_id=pr.id) OR EXISTS (SELECT 1 FROM json_each(u.groups) j WHERE j.value=` + group + `)))`
}

func (p caller) inGroup(group string) bool { return slices.Contains(p.Groups, group) }

// approves reports whether the caller is an approver of a product: one of its owners, or in the approver group (MEM-007). Tokens and
// break-glass sessions never are (GRT-020).
func (p caller) approves(product, group string) bool {
	return !p.IsToken() && !p.BreakGlass && (p.Owns(product) || group != "" && p.inGroup(group))
}

// decide is the gate in front of every decision (GRT-020, MEM-007, MEM-008): nil when the caller may decide what requester asked for.
func (p caller) decide(from approverSource, requester string) error {
	approver := p.approves(from.product, from.group)
	switch {
	case p.IsToken():
		return forbid("token_not_allowed", "tokens cannot decide requests")
	case p.BreakGlass:
		return forbid("break_glass_not_allowed", "break-glass sessions cannot decide requests")
	case approver && p.UserID == requester:
		return forbid("self_approval", "the approver must differ from the requester")
	case approver, from.alone && p.UserID != requester && p.Global():
		return nil
	}
	return forbid("forbidden", "only the product's approvers (owners or approver group) can decide this")
}

// decidable is decide for a request in the given status, with e as the audit entry of a refusal.
func (p caller) decidable(from approverSource, requester, status string, e audit.Event) error {
	if err := p.decide(from, requester); err != nil {
		return denied(err, e)
	}
	if status != requested {
		return undecided()
	}
	return nil
}

func undecided() *refusal { return conflict("invalid_state", "this is not awaiting a decision") }
