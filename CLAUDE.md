# Control 8

Governance control plane for Kubernetes: namespaces, asset catalog, raw-manifest stacks (server-side apply), policy, environment tiers with time-boxed, elevated-approved prod access grants, audit. "The only door onto the cluster." Docker + **Parachute** (sidecar image) is a later, optional track.

## Where things are

- Intent: `docs/vision.md`
- Build contract: `docs/specs/` (start at `docs/specs/README.md`: glossary, v1 scope, non-goals, decision log)
- Kubernetes runtime: `docs/specs/08-kubernetes-runtime.md`; prod access grants: `docs/specs/09-prod-access-grants.md`; live events/SSE: `docs/specs/10-events.md`; automatic releases, scanner and Git: `docs/specs/14-releases-and-gitops.md`; SPA: `docs/specs/06-ui.md`
- API contract: `docs/specs/openapi.yaml`
- Parachute's own specs (reference only, separate repo, Docker track): `~/Desktop/parachute/docs/specs/`

## Hard rules

- Only `internal/runtime/*` drivers mutate targets; only the deployment worker (`internal/api/worker.go`) calls them. Kubernetes writes use server-side apply, field manager `control-8`, **never `Force: true`**.
- Never write a cluster object that lacks this stack's `control-8/stack` label or carries Argo tracking labels/annotations; no adoption except D-171 below. Argo-owned assets are register-only.
- Never prune or delete PVCs; never delete Kubernetes namespaces.
- Raw manifests only: no Helm, Kustomize or templating in v1. Kind allow-list in 08 (no Secrets, RBAC, CRDs, cluster-scoped kinds).
- Managed rollout (patch image, apply, health wait, re-apply previous revision) is the **only** rollback Control 8 implements, Kubernetes only, no data snapshots. Docker stacks (later) never get Control 8 rollback: they talk to Parachute over HTTP only (`GET /v1/status`, `POST /v1/approve`, `POST /v1/update`) plus `parachute.*` labels; never import Parachute code or read its state file.
- Prod stacks: every apply, teardown, image update and deployment approval checks for an active access grant (`grants.Require`) at request time **and** when the worker starts; record `grant_id` (or `grant_bypass=break_glass`) in the audit event. **Exception (D-158):** in an environment with `release_mode: automatic`, a `managed_rollout` apply or image update needs no grant and no approver; the release checks (policy, pinned digest, scan, rollback) run at request time and when the worker starts instead, and the audit event records `release_mode`. Database changes and scan exceptions still need a second person. One approver, a member of the namespace's `approver_group` (owning product team), never the requester; no global approver group. A rollout already running finishes or rolls back after grant expiry; no new apply starts.
- Digest poll never applies to prod stacks on its own; it only reports.
- Safety profile and environment tier are shown everywhere a stack or deployment appears. Exception (D-164): the product and app pages mark only As-is; managed rollout is the default there.
- Config, targets (`C8_TARGETS`), API tokens (`C8_TOKENS`, hashes only) and credentials come from Kubernetes ConfigMaps/Secrets as env (`envFrom`, optional `_FILE`). No UI/API endpoint creates or edits tokens, targets or credentials in v1. Secret content is never stored in the DB, logged, or returned by an API.
- Control 8 runs as non-root UID 10001.
- Every state-changing endpoint writes one audit event **and** publishes its event (`docs/specs/10-events.md`) after the DB commit. Event delivery always goes through the same authz checks as REST.
- The UI is a React + Vite + TS SPA in `web/`, embedded via `go:embed`; it uses only the public `/api/v1` API and `GET /api/v1/events` (generated client, no UI-only endpoints). No interval polling where an event exists.
- Cluster state comes from shared informers (watch); list polling is only a fallback/resync. Never list the API server per change.
- SQLite stays; events are in-memory only (replay buffer).
- Products (M17+, `docs/specs/12-products.md`): prod grants are scoped (target, namespace, product); the approver group comes from the product (only the built-in `unassigned` product falls back to the namespace group). Effective role = highest of global, namespace and product bindings. Effective tier = strictest of environment, namespace, target (`staging` is prod by default). Migrations are plan → apply in one transaction, audited per entity, never touch a cluster except explicit adoption items.
- Membership (M17c): non-members see nothing of a product: it answers exactly like one that does not exist (D-166); non-prod deploys need product role ≥ operator (no grant); prod-tier (staging, prod) deploy-class requests without an **active** EA grant are refused with 403 `grant_required` before any row/plan/queue entry is created, and the worker re-check stays. Approvers = owners OR approver group, never the requester; empty set ⇒ `global_admin` fallback only. The last owner cannot be removed.
- Every outward string (API, SSE, audit, webhooks, logs, plans, diffs, steps) goes through `internal/redact` (M17e); fail closed; never show secret values; diffs of hidden fields show only `changed (hidden)`. Dry runs never write and never hold the stack mutex.
- Release checks fail closed: no scanner answer, no release. Nothing skips them, break-glass included. Control 8 only reads Git; apps it manages are 409 `git_managed` in the UI and API, and a removed folder never tears anything down (`docs/specs/14-releases-and-gitops.md`).
- `cmd/devidp` is dev-only (build tag, loopback, explicit insecure flag) and must never be built into the release image.
- Discovery (M19+, `docs/specs/11-discovery.md`) is read-only: separate informers, never Secrets/ConfigMaps, findings never block or write. Only an adopt deployment may label pre-existing objects (metadata only, planned uids, no pod-template change, generation must not change); never adopt tool-managed (Argo/Flux/Helm/operator) objects; never force.
- An app from Git reaches prod only with `accessLevel: prod` in its `app.yaml` (D-168), for everyone, on top of the other prod rules. A version for an untagged image comes from the UI or a listed pipeline (D-169, D-170); `pull_request*` runs are always refused.
- `adopt: true` (D-171) is the only adoption: labels and field ownership only, checked in full before the first write, never tool-managed objects.
- No new dependencies or scope beyond v1 without a decision-log row in `docs/specs/README.md`.

## UI components

Build web screens from the shared components in `web/src/components/ui/` and MUI (D-177); never raw HTML tables, buttons or hand-rolled cards/dialogs.
Toast after every mutation, `ConfirmDialog` for destructive actions, theme tokens only, axe clean in both themes (light, dark). See "UI conventions" in `docs/specs/06-ui.md`.

## Build workflow

1. Follow `docs/specs/07-roadmap.md` milestone by milestone (M0..M16 built; then in this order: M17, M17c, M17d, M17e, M17b, M18, M18c, M18b, M19..M21; Docker track D1..D3 only when the owner asks); one milestone per session.
2. Read the specs the milestone cites first; meet its acceptance criteria; cite requirement IDs in tests.
3. `make test` (and `make test-k8s` against kind where the milestone needs a cluster; `make web-test` / `make e2e` from M13) must pass before a milestone is done.
4. If a spec is ambiguous, choose the smallest reading and record it in the decision log.
5. Do not commit or push unless the owner asks.
