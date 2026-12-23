package audit

import "encoding/json"

// Details are the facts an entry can record. Every key the log uses is declared here, and only the ones that are set are stored.
// Passwords, tokens and other secret values never belong in it (DOM-010).
type Details struct {
	// Why and how it ended.
	Reason     string   `json:"reason,omitempty"`
	Error      string   `json:"error,omitempty"`
	Status     string   `json:"status,omitempty"`
	Action     string   `json:"action,omitempty"`
	Allowed    *bool    `json:"allowed,omitempty"`
	Violations []string `json:"violations,omitempty"`

	// What it was about.
	Product         string `json:"product,omitempty"`
	Application     string `json:"application,omitempty"`
	App             string `json:"app,omitempty"`
	Asset           string `json:"asset,omitempty"`
	Slug            string `json:"slug,omitempty"`
	Name            string `json:"name,omitempty"`
	Stack           string `json:"stack,omitempty"`
	Environment     string `json:"environment,omitempty"`
	EnvironmentTier string `json:"environment_tier,omitempty"`
	Tier            string `json:"tier,omitempty"`
	Target          string `json:"target,omitempty"`
	Namespace       string `json:"namespace,omitempty"`
	Deployment      string `json:"deployment,omitempty"`
	ManagedBy       string `json:"managed_by,omitempty"`
	Path            string `json:"path,omitempty"`
	IP              string `json:"ip,omitempty"`

	// What changed. Old and New are policy rules.
	From     string          `json:"from,omitempty"`
	To       string          `json:"to,omitempty"`
	FromTier string          `json:"from_tier,omitempty"`
	ToTier   string          `json:"to_tier,omitempty"`
	Was      string          `json:"was,omitempty"`
	Old      json.RawMessage `json:"old,omitempty"`
	New      json.RawMessage `json:"new,omitempty"`
	Deleted  bool            `json:"deleted,omitempty"`

	// Releases.
	Number        int    `json:"number,omitempty"`
	Revision      int    `json:"revision,omitempty"`
	BaseRevision  int    `json:"base_revision,omitempty"`
	Workload      string `json:"workload,omitempty"`
	Container     string `json:"container,omitempty"`
	Version       string `json:"version,omitempty"`
	CreatedBy     string `json:"created_by,omitempty"`
	RequestedBy   string `json:"requested_by,omitempty"`
	GrantID       string `json:"grant_id,omitempty"`
	GrantBypass   string `json:"grant_bypass,omitempty"`
	ReleaseMode   string `json:"release_mode,omitempty"`
	ScanException string `json:"scan_exception,omitempty"`
	Commit        string `json:"commit,omitempty"`
	AccessLevel   string `json:"access_level,omitempty"`
	Result        string `json:"result,omitempty"`
	Rollback      string `json:"rollback,omitempty"`
	RolledBackTo  int    `json:"rolled_back_to,omitempty"`

	// The pipeline run behind a release (D-170).
	Ref         string `json:"ref,omitempty"`
	Event       string `json:"event,omitempty"`
	GitHubActor string `json:"github_actor,omitempty"`
	SHA         string `json:"sha,omitempty"`
	RunID       string `json:"run_id,omitempty"`

	// People and access.
	User               string   `json:"user,omitempty"`
	Requester          string   `json:"requester,omitempty"`
	Role               string   `json:"role,omitempty"`
	RequestedRole      string   `json:"requested_role,omitempty"`
	GrantedRole        string   `json:"granted_role,omitempty"`
	IdpGroup           string   `json:"idp_group,omitempty"`
	Group              string   `json:"group,omitempty"`
	Groups             []string `json:"groups,omitempty"`
	ApproverGroup      string   `json:"approver_group,omitempty"`
	Bindings           []string `json:"bindings,omitempty"`
	DurationMinutes    int      `json:"duration_minutes,omitempty"`
	ApprovedAsFallback bool     `json:"approved_as_fallback,omitempty"`

	// Configuration read at start.
	Bootstrap   bool         `json:"bootstrap,omitempty"`
	Added       []string     `json:"added,omitempty"`
	Removed     []string     `json:"removed,omitempty"`
	TierChanged []TierChange `json:"tier_changed,omitempty"`
}

// TierChange is a target whose tier changed in the configuration.
type TierChange struct {
	Name string `json:"name"`
	From string `json:"from"`
	To   string `json:"to"`
}
