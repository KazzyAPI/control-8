// Package audit writes the append-only audit log (DOM-008, DOM-009).
package audit

import (
	"encoding/json"
	"time"

	"github.com/KazzyAPI/control-8/internal/store"
)

// Outcomes of an audited action.
const (
	Success = "success"
	Denied  = "denied"
	Failed  = "failed"
)

// Event is one entry as the caller describes it. ActorType defaults to system and Outcome to Success.
type Event struct {
	ActorType, ActorID, ActorDisplay, AuthMethod string
	Namespace, Action, TargetType, TargetID      string
	Outcome                                      string
	Details                                      Details
	RequestID                                    string
}

// Record is a stored entry and the AuditEvent of the API. Details stay as they were written, because the log is append-only and older
// entries can hold keys that are no longer used.
type Record struct {
	ID           int64           `json:"id"`
	At           string          `json:"at"`
	ActorType    string          `json:"actor_type"`
	ActorID      *string         `json:"actor_id"`
	ActorDisplay *string         `json:"actor_display"`
	AuthMethod   *string         `json:"auth_method"`
	Namespace    *string         `json:"namespace"`
	Action       string          `json:"action"`
	TargetType   *string         `json:"target_type"`
	TargetID     *string         `json:"target_id"`
	Outcome      string          `json:"outcome"`
	Details      json.RawMessage `json:"details"`
	RequestID    *string         `json:"request_id"`
}

// Records reads the log.
var Records = store.Table[Record]{
	Select: `SELECT id,at,actor_type,actor_id,actor_display,auth_method,namespace_id,action,target_type,target_id,outcome,details,request_id FROM audit_event`,
	Scan: func(row store.Row) (r Record, err error) {
		var details string
		err = row.Scan(&r.ID, &r.At, &r.ActorType, &r.ActorID, &r.ActorDisplay, &r.AuthMethod, &r.Namespace, &r.Action, &r.TargetType,
			&r.TargetID, &r.Outcome, &details, &r.RequestID)
		r.Details = json.RawMessage(details)
		return r, err
	},
}

// Insert appends one entry and returns it as stored. Details must already be redacted by the caller (DOM-010).
func Insert(db store.Queryer, e Event) (Record, error) {
	r := Record{At: store.Ts(time.Now()), ActorType: e.ActorType, ActorID: store.Null(e.ActorID), ActorDisplay: store.Null(e.ActorDisplay),
		AuthMethod: store.Null(e.AuthMethod), Namespace: store.Null(e.Namespace), Action: e.Action, TargetType: store.Null(e.TargetType),
		TargetID: store.Null(e.TargetID), Outcome: e.Outcome, RequestID: store.Null(e.RequestID)}
	if r.ActorType == "" {
		r.ActorType = "system"
	}
	if r.Outcome == "" {
		r.Outcome = Success
	}
	details, err := json.Marshal(e.Details)
	if err != nil {
		return Record{}, err
	}
	r.Details = details
	res, err := db.Exec(`INSERT INTO audit_event(at,actor_type,actor_id,actor_display,auth_method,namespace_id,action,target_type,target_id,outcome,details,request_id)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, r.At, r.ActorType, r.ActorID, r.ActorDisplay, r.AuthMethod, r.Namespace, r.Action, r.TargetType,
		r.TargetID, r.Outcome, string(details), r.RequestID)
	if err != nil {
		return Record{}, err
	}
	r.ID, err = res.LastInsertId()
	return r, err
}
