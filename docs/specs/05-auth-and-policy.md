# 05 Auth and policy

No custom identity product: the company's own provider for humans, scoped tokens for agents, one break-glass login for emergencies. Prod deploys additionally need a time-boxed access grant with elevated approval (09).

## Principals

| Principal | How | `auth_method` |
|---|---|---|
| Human | The company's provider: OpenID Connect, or GitHub's OAuth, both with PKCE → server session cookie | `oidc` |
| Emergency admin | Local break-glass login → session cookie | `break_glass` |
| Agent / script | `Authorization: Bearer c8_...` | `token` |

## Company sign-in (one provider)

| ID | Rule |
|---|---|
| AUTH-001 | Discovery from `C8_OIDC_ISSUER` when it is first needed; redirect `C8_PUBLIC_URL/auth/callback`. Scopes: `openid profile email`, and what the groups need at this provider. `groups` is only asked for where the provider has that scope or does not say, because many refuse a sign-in with a scope they do not know. `C8_OIDC_SCOPES` replaces the list. An issuer that ends in `/login/oauth` is GitHub, which has no OpenID Connect for people: OAuth and its API are used instead. |
| AUTH-002 | Validate `state`, `nonce`, PKCE verifier, ID token signature/iss/aud/exp (go-oidc verifier). The three secrets of an attempt are in one cookie for 10 minutes, which works once and over https has the `__Host-` prefix, so that a neighbouring host cannot plant its own. |
| AUTH-003 | User keyed by (`iss`,`sub`); upsert email, name and groups. The name is shown with the account behind it (`preferred_username`, else the email, else the `sub`), because people can often choose their name themselves. Groups come from the claim `C8_OIDC_GROUPS_CLAIM` (a list, a single name, or an object with the names as keys) in the ID token, else in the user info, which must be about the same `sub`. Google: the domain and the groups from Cloud Identity. Entra: Microsoft Graph when the token says that it left them out. GitHub: organizations and teams. No claim = no groups; a provider that cannot be asked = no sign-in (`groups_unavailable`), so that nobody works with fewer rights without knowing. |
| AUTH-004 | Roles and approver-group membership are recomputed from groups at every login; stored groups are a cache. |
| AUTH-005 | Session cookie `__Host-c8_session`: 32 random bytes, `HttpOnly`, `Secure`, `SameSite=Lax`, 8 h absolute expiry; DB stores SHA-256 only. Logout deletes the row, and expired rows are removed. Over https every answer carries `Strict-Transport-Security`. Only when `C8_PUBLIC_URL` is a local http address (01) the cookie is `c8_session` without `Secure`. |
| AUTH-006 | A user with no matching role binding can log in, sees nothing, and reads whom to ask (D-166). |
| AUTH-007 | Every provider in [sign-in.md](../ops/sign-in.md) has a test with a stand-in at its real address, which answers as its documentation says and refuses scopes it does not know. |
| AUTH-008 | `C8_OIDC_ORGANIZATION`: only people of these organizations sign in, and only groups of theirs count: the organization itself, what is below it (`acme/…`) and addresses in it (`…@acme.com`). Everybody else is refused (`wrong_organization`, audited as denied) without an account. Config requires it for `accounts.google.com`, `github.com` and `gitlab.com`, where anybody can have an account and name a group as they like. |
| AUTH-009 | `GET /api/v1/sign-in` works without a session and says what the sign-in page offers: the provider's name, whether there is a break-glass password, and the callback address. Why a provider does not answer is only for global admins. |

## Break-glass

| ID | Rule |
|---|---|
| AUTH-010 | Enabled only when `C8_BREAKGLASS_HASH` (Secret env, or `_FILE`) holds an argon2id PHC string. Username fixed: `breakglass`. |
| AUTH-011 | Grants `global_admin`. Session expiry 1 h. Skips the prod grant check (GRT-016), cannot approve access grants (GRT-020). |
| AUTH-012 | Every login attempt (success or fail) is audited (`auth.break_glass`). Every action of a break-glass session is audited with `auth_method=break_glass`; prod actions add `grant_bypass=break_glass`. |
| AUTH-013 | Per 15 min: 5 failed attempts per client (the address the nearest proxy reports, together with that proxy) and 50 per connecting address → 429 for the rest of the window. Behind an ingress everybody has the same address, so a stranger must not be able to lock the emergency sign-in for all. An attempt counts before the password is checked, and one password is checked at a time. |
| AUTH-014 | While any break-glass session is open, every page tells every global admin so, with the time it ends at the latest (`break_glass_until` in `/me`, for global admins only); the webhook (if set) receives `break_glass.login`. |
| AUTH-015 | `control8 hash-password` subcommand reads a password from stdin and prints the PHC string. |

## Roles and group mapping

| Role | Can |
|---|---|
| `viewer` | Read namespace: assets, stacks, revisions, deployments, services, namespace audit |
| `operator` | viewer + register/update assets, create stacks/revisions, request deployments, teardowns and image updates (prod: with a grant), request access grants, cancel own requests |
| `admin` | operator + approve/reject deployments (not own; prod: with a grant), clear `rollout_frozen` by deploying, edit namespace policy, delete assets |
| `global_admin` | admin on all namespaces + namespaces CRUD, tiers, `approver_group`, global policy, role bindings, all audit (targets and tokens are config, D-49/D-11) |
| *approver* | Not a role. Since M17c: a product's **owners** or members of its optional `approver_group` (MEM-007), never the requester; for the built-in `unassigned` product: members of `namespace.approver_group`. Approves access requests and EA grants for that product. Gives no deploy right by itself |

| ID | Rule |
|---|---|
| AUTH-020 | `role_binding(idp_group, namespace|null, role)`. Effective role per namespace = highest of all bindings matching any of the user's groups; `namespace=null` + `global_admin` = global admin; `null` namespace with another role applies to every namespace. |
| AUTH-024 | Since M17 (PRD-010/011): bindings may target a **product** (at most one of namespace/product). Effective role on a stack = highest of global, `stack.namespace` and the stack's product bindings; on a namespace = global + namespace; on a product/application = global + product. Highest wins, no deny. Tests: httptest matrix (binding kind × resource kind × role). |
| AUTH-025 | Discovery (M19+): discovered workloads and findings are visible per DSC-022/024 (mapped-namespace viewers, product role holders for attributed workloads, `global_admin` for unmapped/system). Namespace mappings and discovery settings are `global_admin`. Adoption needs `operator` on the product + `allowed_products`; prod adoption/release are grant-gated (DSC-045/049). Migration plans: MIG-008. |
| AUTH-026 | (M17c) Product **membership** (MEM-001..003): non-members see nothing of a product (D-166); on stacks of non-`unassigned` products namespace bindings grant at most `viewer` and deploy-class actions need product role ≥ `operator`. Product **owners** (MEM-004) are implicit product `admin`s. Resolution order for a stack of product P: `global_admin` → max(product role from group bindings, direct user binding, owner ⇒ admin) → namespace binding capped at viewer. |
| AUTH-027 | (M17c) **Approver set** for access requests and EA grants of product P = owners ∪ `approver_group` members, minus the requester; empty ⇒ `fallback_required`, decided only by `global_admin` (MEM-007/008). Break-glass and tokens never approve. |
| AUTH-028 | **Non-prod: membership is enough.** On non-prod stacks of a product, product role ≥ `operator` (direct, via group, or owner) is sufficient to dry-run and deploy: no grant, no approval (unless POL-R9 protected-DB 4-eyes applies), no namespace binding needed. `viewer` stays as an explicit **read-only membership level** for people who must not deploy (auditors, stakeholders); approved access requests default to `operator` (amends MEM-009). Non-members — even with a namespace binding — cannot deploy or dry-run (403 `not_a_member` with a product access request link). Precedence for a stack of product P (supersedes AUTH-020/024 for non-`unassigned` products, consistent with MEM-003): `global_admin` → product role (max of group binding, direct binding, owner ⇒ admin) → namespace binding capped at `viewer`; then tier: non-prod → done, prod-tier → GRT-030. `unassigned` keeps AUTH-020 namespace semantics plus the grant gate. |
| AUTH-021 | Bootstrap: `C8_BOOTSTRAP_ADMIN_GROUP` (optional) — on startup, if no `global_admin` binding exists, create one for that group. Otherwise use break-glass. |
| AUTH-022 | Role checks use `internal/authz`; prod checks are in ARC-004. Handlers call them before any work. Denials are audited (`outcome=denied`). |
| AUTH-023 | Approver-group membership comes only from IdP groups (no role binding, no token). Approval actions require a session (tokens → 403 `token_not_allowed`). |

## API tokens (static, from config)

Tokens are not minted through the UI or API in v1 (D-11). They are defined in env `C8_TOKENS`, injected from a Kubernetes Secret via `envFrom`, and only hashes ever reach Control 8.

```json
[{"name": "ci-shop", "owner_sub": "8f2c1d0a-example-sub", "namespace": "shop", "role": "operator",
  "sha256": "9f2c...e1", "expires_at": "2027-06-30T00:00:00Z"}]
```

| ID | Rule |
|---|---|
| AUTH-030 | Plaintext format `c8_` + 32 random bytes base32 (no padding). `control8 gen-token` prints a new plaintext and its SHA-256; the plaintext goes to the client's own Secret, the hash into Control 8's `C8_TOKENS`. |
| AUTH-031 | Entry fields: `name` (unique), `owner_sub` (`subject` in `/me`; the People page shows it), `namespace` (null = every namespace the owner has), `role`, `sha256`, `expires_at` (required, ≤ 365 d from startup). Invalid JSON, duplicate names/hashes or missing fields → exit 2 naming the entry. |
| AUTH-032 | Owner = the user whose OIDC `sub` equals `owner_sub` (exact match; stable, unlike email) and who has logged in at least once; none or more than one → token rejected (401) and a startup warning. Effective permission = min(token role, owner's current role); prod actions need the owner's active grant (GRT-015). |
| AUTH-033 | On startup, `C8_TOKENS` is synced into the `token` table (hash + metadata only); entries no longer present are marked revoked. Revoke = remove the entry from the Secret and roll out Control 8. Audit `token.config_sync` (system) lists added/removed names. |
| AUTH-034 | Tokens cannot request/approve/deny/revoke grants or change role bindings (403 `token_not_allowed`). `last_used_at` updated at most once per minute. Expired/revoked → 401. |
| AUTH-035 | Tokens are only accepted in the `Authorization` header. |

Shortcut accepted: owner's role and approver groups are taken from groups cached at last login, so a group removed in the IdP only takes effect at next login or token expiry.

Later (not v1): token minting/revocation via API/UI.

## Event stream authorization

| ID | Rule |
|---|---|
| AUTH-040 | `GET /api/v1/events` accepts the session cookie or a bearer token; same principal resolution as REST. |
| AUTH-041 | Each event is delivered only if the principal could `GET` the resource now (10 filter table): namespace role ≥ viewer; grants to requester, approvers, product admins and global_admin (one rule for reading and for events: `seesGrant`); global audit to global_admin. No event bypasses these checks. | Since M17, holders of a product role also receive the stack/deployment/revision events of that product's stacks and `product.*`/`application.*`/`environment.*` events (PRD-011).
| AUTH-042 | Roles are re-read on each event (cheap, cached per principal for 10 s), so a role binding removal stops delivery within 10 s; session/token invalidation closes the stream at the next heartbeat (EVT-014). |
| AUTH-043 | Payloads never contain secrets, token hashes, kubeconfig references beyond what REST returns, or deployment output. |

## Policy

Policies exist at `global` scope (one row, seeded with defaults) and per `namespace` (optional). Evaluation is a pure function `policy.Evaluate(effectiveRules, revisionInput) -> PolicyResult`, unit-tested with table tests. The prod grant gate is **not** a policy rule; it is checked per action (09).

### Rules document

| Key | Type | Default (global seed) | Merge (global + namespace) |
|---|---|---|---|
| `allowed_registries` | []string prefix, on path boundaries (`ghcr.io/acme` does not match `ghcr.io/acme-evil`) | `[]` (= any) | Namespace entries must be within global ones (else PUT rejected); effective = namespace list if set, else global |
| `allowed_k8s_namespaces` | []string glob (`*` suffix only) | `[]` (= any, minus the fixed denylist) | intersection |
| `required_labels` | []string keys | `[]` | union |
| `protected_db_approval` | bool | `true` | OR |
| `allowed_safety_profiles` | []profile | `["managed_rollout","as_is","parachute"]` | intersection |
| `allowed_bind_prefixes` | []string abs paths | `[]` | intersection (namespace within global). Governs Kubernetes `hostPath` and Docker bind mounts |
| `allow_privileged` | bool | `false` | AND |
| `allowed_products` | []product slug | `[]` (= any) | intersection (M17, PRD-012) |

### Rule evaluation (per revision)

| ID | Check | Runtime | Result on failure |
|---|---|---|---|
| POL-R1 | Every image (Kubernetes: containers, initContainers, ephemeral; Docker: services) starts with an `allowed_registries` prefix (no registry ⇒ `docker.io/library/` or `docker.io/<ns>/`) | both | `registry_not_allowed` |
| POL-R2 | Every workload (Kubernetes object `metadata.labels`; Docker service `labels`) has every `required_labels` key | both | `label_missing` |
| POL-R3 | `safety_profile` ∈ `allowed_safety_profiles` | both | `safety_profile_not_allowed` |
| POL-R4 | Kubernetes `hostPath` volumes / Docker bind mounts and secret host paths lie under an `allowed_bind_prefixes` entry (after clean, no `..`). Default empty ⇒ all forbidden | both | `host_path_not_allowed` |
| POL-R6 | No user label/annotation in Control 8's or Argo's prefixes (K8S-025; Docker: 04) | both | `label_forbidden` |
| POL-R7 | Kubernetes, what the *baseline* Pod Security Standard forbids and a little more: `privileged`, `allowPrivilegeEscalation: true`, `hostNetwork`/`hostPID`/`hostIPC`, `hostPort`, `hostProcess`, capabilities outside the baseline list, `procMount`, `Unconfined` seccomp or AppArmor (field or annotation), SELinux user, role or unusual type, sysctls outside the safe list, a `host` in a probe or lifecycle hook, `Service.spec.externalIPs` (CVE-2020-8554), Ingress `*-snippet` annotations (CVE-2021-25742). Docker: `privileged`, `pid: host`, `network_mode: host`, `cap_add SYS_ADMIN|ALL`, docker.sock mount. All require `allow_privileged` | both | `privileged_not_allowed` |
| POL-R9 | `protected_db_approval` and the revision has `database_services` and (first apply, or any database workload's rendered spec differs from the deployed revision, or profile changes). Applies to image updates too | both | `requires_approval=true`, reason `protected_database` |
| POL-R10 | Teardown of a stack with `database_services` under `protected_db_approval` | both | deployment `pending_approval` |
| POL-R12 | Every kind in K8S-021 allow-list; no cluster-scoped objects | kubernetes | `kind_not_allowed` |
| POL-R13 | Mapped Kubernetes namespace matches `allowed_k8s_namespaces` (if non-empty) and is not `kube-*`, `default` or the namespace Control 8 itself runs in (always; a pod there could use its credentials); manifest `metadata.namespace` empty or equal (K8S-022) | kubernetes | `namespace_not_allowed` |
| POL-R14 | No `Secret` objects (K8S-023) | kubernetes | `kind_not_allowed` |
| POL-R16 | (M17e) Literal env value with a sensitive name or credential-like value (RED-004/005) | both | warning `literal_secret_value` (not a violation) |
| POL-R15 | Placing an application in a namespace: its product ∈ `allowed_products` (if non-empty) | both | 403 `product_not_allowed_in_namespace` (checked at stack create, PRD-012) |
| POL-R5, R8, R11 | *(Docker track)* digest-pinned refs on `parachute`, Parachute configured, no `build:` (04) | docker | as in 04 |

Violations block (DOM-003). `requires_approval` creates the deployment as `pending_approval`; an `admin` other than the requester approves (DOM-004), with a grant on prod.

Policy changes are audited (`policy.update`) with old and new rules. Stored revisions are re-evaluated at deployment request time and when the worker starts; a revision that no longer passes is refused (422 `policy_violation`). A policy that cannot be read refuses as well.

### Two independent approvals

| Approval | Who | When | Spec |
|---|---|---|---|
| Elevated approval of an **access grant** | one member of the namespace's `approver_group` ≠ requester | Before any prod deploy; time-boxed | 09 |
| 4-eyes **deployment** approval (protected DB) | namespace `admin` ≠ requester (with a grant on prod) | Per deployment touching database workloads | POL-R9/R10 |
