package api

import (
	"github.com/KazzyAPI/control-8/internal/digest"
	"github.com/KazzyAPI/control-8/internal/inventory"
	"github.com/KazzyAPI/control-8/internal/policy"
	rt "github.com/KazzyAPI/control-8/internal/runtime"
	k8s "github.com/KazzyAPI/control-8/internal/runtime/kubernetes"
	"github.com/KazzyAPI/control-8/internal/scan"
)

// Problem is an error answer (API-003). The fields after Code belong to the codes that need them.
type Problem struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail"`
	Code   string `json:"code"`

	// Of grant_required: what to ask for, who can approve it, and what the caller already asked for (GRT-030).
	Scope        *GrantScope `json:"scope,omitempty"`
	Approvers    []string    `json:"approvers,omitempty"`
	PendingGrant *OpenGrant  `json:"pending_grant,omitempty"`
	RequestURL   string      `json:"request_url,omitempty"`

	// Checks are how far the release checks got.
	Checks []Check `json:"checks,omitempty"`

	// Of git_managed: the app's folder, and its address on the Git host.
	Path string `json:"path,omitempty"`
	URL  string `json:"url,omitempty"`
}

// GrantScope is what one grant covers.
type GrantScope struct {
	Target      string  `json:"target"`
	Namespace   string  `json:"namespace"`
	Product     string  `json:"product"`
	Environment *string `json:"environment"`
}

// OpenGrant is a grant that waits or has not started yet.
type OpenGrant struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// User is a person as others see them.
type User struct {
	ID    string  `json:"id"`
	Name  string  `json:"display_name"`
	Email *string `json:"email"`
}

// SignInOptions says how people sign in here.
type SignInOptions struct {
	// Provider is what the button of the company sign-in calls it; null when there is none.
	Provider    *string `json:"provider"`
	CallbackURL string  `json:"callback_url"`
	BreakGlass  bool    `json:"break_glass"`
	// Problem tells a global admin why nobody can sign in with the provider now.
	Problem *string `json:"problem"`
}

// Me is the Principal: who the caller is, what they may do and what waits for them.
type Me struct {
	ID          string `json:"id"`
	Name        string `json:"display_name"`
	AuthMethod  string `json:"auth_method"`
	GlobalAdmin bool   `json:"global_admin"`
	// Subject is how the sign-in provider knows the person. The configuration names the owner of a token with it (AUTH-031).
	Subject *string `json:"subject"`
	// CSRF is null for tokens.
	CSRF                *string         `json:"csrf_token"`
	ApproverFor         []string        `json:"approver_for"`
	ApproverForProducts []string        `json:"approver_for_products"`
	Namespaces          []NamespaceRole `json:"namespaces"`
	ActiveGrants        []Grant         `json:"active_grants"`
	Memberships         []Membership    `json:"memberships"`
	OwnerOf             []string        `json:"owner_of"`
	Pending             Pending         `json:"pending_requests"`
	ApprovalQueue       int             `json:"approval_queue_count"`
	// BreakGlassUntil tells a global admin that an emergency session is open, and when it ends at the latest (AUTH-014).
	BreakGlassUntil *string `json:"break_glass_until"`
}

// NamespaceRole is the caller's role in one namespace.
type NamespaceRole struct {
	Slug string `json:"slug"`
	Role string `json:"role"`
}

// Membership is the caller's role on one product and where it comes from: user, group or owner.
type Membership struct {
	Product string `json:"product"`
	Role    string `json:"role"`
	Via     string `json:"via"`
}

// Pending is what the caller asked for and nobody has decided yet.
type Pending struct {
	Access []AccessRequest `json:"access"`
	Grants []Grant         `json:"grants"`
}

// Binding is a RoleBinding: a group or a user, and a role on everything, one namespace or one product.
type Binding struct {
	ID        string  `json:"id"`
	Group     string  `json:"idp_group"`
	User      *string `json:"user"`
	Namespace *string `json:"namespace"`
	Product   *string `json:"product"`
	Role      string  `json:"role"`
}

// Token is a configured static token. Its hash is never shown (AUTH-033).
type Token struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	OwnerSub string `json:"owner_sub"`
	// OwnerName is nil until the owner has signed in once; the token does not work before that (AUTH-032).
	OwnerName  *string `json:"owner_name"`
	Namespace  *string `json:"namespace"`
	Role       string  `json:"role"`
	ExpiresAt  string  `json:"expires_at"`
	LastUsedAt *string `json:"last_used_at"`
	RevokedAt  *string `json:"revoked_at"`
}

// Namespace is a mapped Kubernetes namespace.
type Namespace struct {
	ID          string  `json:"id"`
	Slug        string  `json:"slug"`
	Name        string  `json:"display_name"`
	Tier        string  `json:"environment_tier"`
	Approvers   *string `json:"approver_group"`
	Description *string `json:"description"`
	CreatedAt   string  `json:"created_at"`
}

// ProductBase is a product without what depends on the caller, and the payload of product.updated.
type ProductBase struct {
	ID          string   `json:"id"`
	Slug        string   `json:"slug"`
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Owner       *string  `json:"owner"`
	Links       []Link   `json:"links"`
	Approvers   *string  `json:"approver_group"`
	Tags        []string `json:"tags"`
	Builtin     bool     `json:"builtin"`
}

// Product is a product as one caller sees it.
type Product struct {
	ProductBase
	Member bool    `json:"member"`
	MyRole *string `json:"my_role"`
	Owners []User  `json:"owners"`
	Counts Counts  `json:"counts"`
}

// ProductRef is the payload of product.removed.
type ProductRef struct {
	Slug string `json:"slug"`
}

// Link is a labelled address on a product.
type Link struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

// Counts are what the caller can see of a product.
type Counts struct {
	Applications int `json:"applications"`
	Tally
}

// Totals are the Counts of an overview.
type Totals struct {
	Apps int `json:"apps"`
	Tally
}

// Tally counts the stacks of a product that the caller can see, and its grants. OpenFindings is always 0 until discovery is built (M20).
type Tally struct {
	Stacks       int `json:"stacks"`
	Prod         int `json:"prod"`
	NonProd      int `json:"non_prod"`
	Unhealthy    int `json:"unhealthy"`
	OpenFindings int `json:"open_findings"`
	ActiveGrants int `json:"active_grants"`
}

// Member is somebody with a role on a product. Group is set when Via is group.
type Member struct {
	User  User    `json:"user"`
	Role  string  `json:"role"`
	Via   string  `json:"via"`
	Group *string `json:"group"`
}

// MembershipChange is the payload of product_membership.updated; a null role means the person was removed.
type MembershipChange struct {
	Product string  `json:"product"`
	User    string  `json:"user"`
	Role    *string `json:"role"`
}

// AccessRequest is somebody asking for a role on a product (MEM-009).
type AccessRequest struct {
	ID        string `json:"id"`
	Product   string `json:"product"`
	Requester User   `json:"requester"`
	Reason    string `json:"reason"`
	Role      string `json:"requested_role"`
	Status    string `json:"status"`
	// Fallback means that nobody but the requester could approve, so a global_admin decides (MEM-008).
	Fallback    bool    `json:"fallback_required"`
	DecidedBy   *string `json:"decided_by"`
	DecidedAt   *string `json:"decided_at"`
	Note        *string `json:"decision_note"`
	GrantedRole *string `json:"granted_role"`
	CreatedAt   string  `json:"created_at"`

	approvers approverSource
}

// Asset is an application. Namespace is its home only when it is from before products (PRD-002). GitPath is its folder in the
// application repository while Git manages it (D-160).
type Asset struct {
	ID           string  `json:"id"`
	Namespace    *string `json:"namespace"`
	Slug         string  `json:"slug"`
	Name         string  `json:"name"`
	Description  *string `json:"description"`
	Owner        *string `json:"owner"`
	ImageRepo    *string `json:"image_repo"`
	ManagedBy    string  `json:"managed_by"`
	ExternalURL  *string `json:"external_url"`
	Product      string  `json:"product"`
	ExternalRef  *string `json:"external_ref"`
	ProdPromoted bool    `json:"prod_promoted"`
	GitPath      *string `json:"git_path"`

	ProductID string `json:"-"`
}

// Removed is the payload of application.updated when the application was deleted.
type Removed struct {
	ID      string `json:"id"`
	Slug    string `json:"slug"`
	Product string `json:"product"`
	Deleted bool   `json:"deleted"`
}

// Environment is one place where the applications of a product run. EffectiveTier is the strictest of its own tier, the namespace's and
// the target's. Deleted is only set in the event of a removal.
type Environment struct {
	ID            string `json:"id"`
	Product       string `json:"product"`
	Name          string `json:"name"`
	Tier          string `json:"tier"`
	Target        string `json:"target"`
	Namespace     string `json:"namespace"`
	Order         int    `json:"order"`
	EffectiveTier string `json:"effective_tier"`
	ReleaseMode   string `json:"release_mode"`
	Deleted       bool   `json:"deleted,omitempty"`

	ProductID   string `json:"-"`
	TargetID    string `json:"-"`
	NamespaceID string `json:"-"`
}

// Overview is the matrix of a product: its applications by environment (PRD-030).
type Overview struct {
	Product      Product          `json:"product"`
	Environments []OverviewColumn `json:"environments"`
	Applications []OverviewApp    `json:"applications"`
	Totals       Totals           `json:"totals"`
}

// OverviewColumn is an environment, or with a null name a place from before environments.
type OverviewColumn struct {
	Name      *string `json:"name"`
	Tier      string  `json:"tier"`
	Target    string  `json:"target"`
	Namespace string  `json:"namespace"`
	Order     int     `json:"order"`
}

// OverviewApp is one row of the matrix.
type OverviewApp struct {
	Slug      string         `json:"slug"`
	Name      string         `json:"name"`
	ManagedBy string         `json:"managed_by"`
	Cells     []OverviewCell `json:"cells"`
}

// OverviewCell is one stack in the matrix.
type OverviewCell struct {
	Environment   *string         `json:"environment"`
	Target        string          `json:"target"`
	Namespace     string          `json:"namespace"`
	Stack         string          `json:"stack"`
	State         string          `json:"state"`
	Profile       *string         `json:"safety_profile"`
	Desired       *int            `json:"desired_revision"`
	Images        []RunningImage  `json:"images"`
	Health        string          `json:"health"`
	DriftCount    int             `json:"drift_count"`
	Rollout       *RolloutOutcome `json:"rollout"`
	PendingGrants int             `json:"pending_grants"`
	OpenFindings  int             `json:"open_findings"`
}

// RunningImage is what one container runs.
type RunningImage struct {
	Container string  `json:"container"`
	Image     string  `json:"image"`
	Digest    *string `json:"digest"`
}

// RolloutOutcome is how the newest rollout ended, or where it is.
type RolloutOutcome struct {
	State  string  `json:"state"`
	Result *string `json:"result"`
}

// Stack is one application in one place. What runs there is what the inventory engine stored last.
type Stack struct {
	ID          string  `json:"id"`
	Namespace   string  `json:"namespace"`
	Slug        string  `json:"slug"`
	Asset       string  `json:"asset"`
	Product     string  `json:"product"`
	Application string  `json:"application"`
	Environment *string `json:"environment"`
	Target      string  `json:"target"`
	Runtime     string  `json:"runtime"`
	Tier        string  `json:"environment_tier"`
	// K8sNS is where the objects go when that is not the namespace's own name (K8S-010).
	K8sNS      *string             `json:"k8s_namespace"`
	State      string              `json:"state"`
	Profile    *string             `json:"safety_profile"`
	Desired    *int                `json:"desired_revision"`
	Health     string              `json:"health"`
	Frozen     bool                `json:"rollout_frozen"`
	Drift      []inventory.Drift   `json:"drift"`
	Digest     *digest.Status      `json:"digest_status"`
	Services   []inventory.Service `json:"services"`
	ObservedAt *string             `json:"observed_at"`
	// ReleaseMode is null off prod.
	ReleaseMode *string `json:"release_mode"`
	// Git is null unless Git manages the stack.
	Git     *GitState `json:"git"`
	LogsURL *string   `json:"logs_url"`

	NamespaceID   string  `json:"-"`
	TargetID      string  `json:"-"`
	ProductID     string  `json:"-"`
	EnvironmentID *string `json:"-"`
	ManagedBy     string  `json:"-"`
	// Mode is the release mode of the environment, also off prod.
	Mode string `json:"-"`
	// Promoted means that the application may go to prod (D-168).
	Promoted bool `json:"-"`
	// GitHash is the fingerprint of what Git asked for last; it is set while Git manages the stack. GitRow is what Git would show.
	GitHash *string  `json:"-"`
	GitRow  GitState `json:"-"`
	// Adopt asks the first deployment to take over what already runs (D-171).
	Adopt bool `json:"-"`
}

// GitState is where a stack stands that Git manages. Version is null when the YAML sets the tag, and empty before the first release.
type GitState struct {
	Path     *string `json:"path"`
	Revision *int    `json:"revision"`
	Status   *string `json:"status"`
	Message  *string `json:"message"`
	Version  *string `json:"version"`
}

// StackRef is the payload of stack.removed.
type StackRef struct {
	Namespace string `json:"namespace"`
	Slug      string `json:"slug"`
}

// Revision is one stored version of a stack's manifests. Lists and events leave out Input and Rendered (AUTH-043).
type Revision struct {
	ID            string        `json:"id"`
	Number        int           `json:"number"`
	Runtime       string        `json:"runtime"`
	Profile       string        `json:"safety_profile"`
	Origin        string        `json:"origin"`
	Base          *int          `json:"base_revision"`
	Input         *string       `json:"manifests_input,omitempty"`
	Rendered      []rt.Object   `json:"rendered,omitempty"`
	Inventory     []k8s.Ref     `json:"inventory"`
	Timeout       int           `json:"rollout_timeout_seconds"`
	DigestPoll    bool          `json:"digest_poll"`
	Databases     []string      `json:"database_services"`
	Policy        policy.Result `json:"policy_result"`
	CreatedBy     string        `json:"created_by"`
	CreatedAt     string        `json:"created_at"`
	Commit        *string       `json:"git_commit"`
	HiddenChanged []string      `json:"hidden_changed,omitempty"`
}

// Check is one automatic release check: policy, pinned, scan or rollback. Its status is passed, failed, exception or skipped.
type Check struct {
	Name   string         `json:"name"`
	Status string         `json:"status"`
	Detail string         `json:"detail"`
	Images []ScannedImage `json:"images,omitempty"`
}

// ScannedImage is what the scanner knows about one image. Blocking counts the findings at or above the limit of the policy.
type ScannedImage struct {
	Image string `json:"image"`
	scan.Counts
	Blocking int `json:"blocking"`
}

// Deployment is one apply or teardown. Lists and events leave out Output (AUTH-043).
type Deployment struct {
	ID            string   `json:"id"`
	Namespace     string   `json:"namespace"`
	Stack         string   `json:"stack"`
	Product       string   `json:"product"`
	Application   string   `json:"application"`
	Environment   *string  `json:"environment"`
	Action        string   `json:"action"`
	Trigger       string   `json:"trigger"`
	Revision      *int     `json:"revision"`
	Runtime       string   `json:"runtime"`
	Profile       *string  `json:"safety_profile"`
	Tier          string   `json:"environment_tier"`
	Status        string   `json:"status"`
	RequestedBy   string   `json:"requested_by"`
	RequestedName *string  `json:"requested_by_name"`
	ApprovedBy    *string  `json:"approved_by"`
	ApprovedName  *string  `json:"approved_by_name"`
	GrantID       *string  `json:"grant_id"`
	GrantBypass   *string  `json:"grant_bypass"`
	Reason        *string  `json:"reason"`
	Rollout       *Rollout `json:"rollout"`
	StartedAt     *string  `json:"started_at"`
	FinishedAt    *string  `json:"finished_at"`
	Error         *string  `json:"error"`
	ReleaseMode   *string  `json:"release_mode"`
	Checks        []Check  `json:"checks"`
	ScanException *string  `json:"scan_exception"`
	Output        *string  `json:"output,omitempty"`

	StackID   string `json:"-"`
	ProductID string `json:"-"`
	Row       int64  `json:"-"`
}

// Rollout is the RolloutStatus: how the workloads of a deployment come up (02).
type Rollout struct {
	State        string               `json:"state"`
	Result       *string              `json:"result"`
	Timeout      int                  `json:"timeout_seconds"`
	Workloads    []k8s.WorkloadHealth `json:"workloads"`
	RolledBackTo *int                 `json:"rolled_back_to"`
}

// Grant is the AccessGrant: time-boxed prod access for one person and one scope (09).
type Grant struct {
	ID            string  `json:"id"`
	Requester     string  `json:"requester"`
	RequesterName *string `json:"requester_name"`
	Target        string  `json:"target"`
	Namespace     string  `json:"namespace"`
	Product       string  `json:"product"`
	Environment   *string `json:"environment"`
	Tier          string  `json:"environment_tier"`
	Reason        string  `json:"reason"`
	Ticket        *string `json:"ticket_ref"`
	Minutes       int     `json:"duration_minutes"`
	Status        string  `json:"status"`
	StartsAt      *string `json:"starts_at"`
	ExpiresAt     *string `json:"expires_at"`
	ApproverGroup string  `json:"approver_group"`
	Approver      *string `json:"approver"`
	ApproverName  *string `json:"approver_name"`
	DecidedAt     *string `json:"decided_at"`
	Note          *string `json:"decision_note"`
	RevokedBy     *string `json:"revoked_by"`
	RevokedAt     *string `json:"revoked_at"`
	RevokeReason  *string `json:"revoke_reason"`
	CreatedAt     string  `json:"created_at"`
	// Fallback means that nobody but the requester could approve, so a global_admin decides (MEM-008).
	Fallback bool `json:"fallback_required"`

	// WantedStart is the start the requester asked for.
	WantedStart *string `json:"-"`
	Row         int64   `json:"-"`

	// stored is the status in the database; the sweeper brings it up to date with Status.
	stored    string
	approvers approverSource
}

// Release is where the newest version of an application stands in one environment (D-169).
type Release struct {
	Environment      string  `json:"environment"`
	Version          *string `json:"version"`
	Revision         *int    `json:"revision"`
	Status           *string `json:"status"`
	Message          *string `json:"message"`
	DeploymentID     *string `json:"deployment_id"`
	DeploymentStatus *string `json:"deployment_status"`
}

// GitStatus is the last look at the application repository.
type GitStatus struct {
	Enabled  bool     `json:"enabled"`
	WebURL   *string  `json:"web_url"`
	Commit   *string  `json:"commit"`
	SyncedAt *string  `json:"synced_at"`
	Error    *string  `json:"error"`
	Items    []GitApp `json:"items"`
}

// GitApp is one folder of the repository.
type GitApp struct {
	Product      string   `json:"product"`
	Application  string   `json:"application"`
	Path         string   `json:"path"`
	Error        *string  `json:"error"`
	Environments []GitEnv `json:"environments"`
}

// GitEnv is one environment of a folder.
type GitEnv struct {
	Environment string  `json:"environment"`
	Tier        string  `json:"environment_tier"`
	Namespace   string  `json:"namespace"`
	Stack       string  `json:"stack"`
	Revision    *int    `json:"revision"`
	Status      *string `json:"status"`
	Message     *string `json:"message"`
}
