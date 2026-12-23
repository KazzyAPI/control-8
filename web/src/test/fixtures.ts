import type { Schemas } from '../api/client'

/** Makes complete objects of the API, so that a test only names what it is about. */
const maker =
  <T extends object>(defaults: T) =>
  (part: Partial<T> = {}): T => ({ ...defaults, ...part })

/** A moment some minutes from now. */
export const inMinutes = (minutes: number) => new Date(Date.now() + minutes * 60_000).toISOString()

export const principal = maker<Schemas['Principal']>({
  id: 'u1',
  display_name: 'Ann',
  auth_method: 'oidc',
  global_admin: true,
  subject: '1092',
  csrf_token: 'tok',
  approver_for: [],
  approver_for_products: [],
  memberships: [],
  owner_of: [],
  pending_requests: { access: [], grants: [] },
  approval_queue_count: 0,
  break_glass_until: null,
  namespaces: [],
  active_grants: [],
})

export const signInOptions = maker<Schemas['SignInOptions']>({
  provider: 'Google',
  callback_url: `${globalThis.location?.origin ?? 'http://127.0.0.1:8123'}/auth/callback`,
  break_glass: true,
  problem: null,
})

/** Somebody with one role in one product, and nothing else. */
export const member = (role: Schemas['Role'], part: Partial<Schemas['Principal']> = {}) =>
  principal({ global_admin: false, memberships: [{ product: 'shop', role, via: 'user' }], ...part })

export const user = maker<Schemas['User']>({ id: 'u1', display_name: 'Ann', email: 'ann@example.test' })

export const product = maker<Schemas['Product']>({
  id: 'p1',
  slug: 'shop',
  name: 'Shop',
  description: null,
  owner: null,
  links: [],
  approver_group: 'leads',
  tags: [],
  builtin: false,
  member: true,
  my_role: 'admin',
  owners: [],
  counts: { applications: 1, stacks: 2, prod: 1, non_prod: 1, unhealthy: 0, open_findings: 0, active_grants: 0 },
})

export const application = maker<Schemas['Asset']>({
  id: 'app1',
  namespace: null,
  slug: 'cart',
  name: 'Cart',
  description: null,
  owner: null,
  image_repo: 'r/api',
  managed_by: 'control8',
  external_url: null,
  product: 'shop',
  external_ref: null,
  prod_promoted: true,
  git_path: null,
})

export const environment = maker<Schemas['Environment']>({
  id: 'e1',
  product: 'shop',
  name: 'dev',
  tier: 'non-prod',
  target: 'home',
  namespace: 'shop-dev',
  order: 1,
  effective_tier: 'non-prod',
  release_mode: 'approval',
})

export const namespace = maker<Schemas['Namespace']>({
  id: 'n1',
  slug: 'shop',
  display_name: 'Shop',
  environment_tier: 'non-prod',
  approver_group: null,
  description: null,
  created_at: '2026-11-01T08:00:00Z',
})

export const service = maker<Schemas['Service']>({
  name: 'Deployment/api',
  kind: 'Deployment',
  desired_replicas: 3,
  ready_replicas: 3,
  state: 'running',
  health: 'healthy',
  image_ref: 'r/api:1',
  image_id: 'sha256:abc',
  is_database: false,
  containers: [{ name: 'api', image: 'r/api:1' }],
})

export const git = maker<Schemas['GitState']>({ path: 'apps/shop/cart', revision: 1, status: 'synced', message: null, version: null })

/** A stack that runs in production, outside every product. */
export const stack = maker<Schemas['Stack']>({
  id: 's1',
  namespace: 'shop',
  product: 'unassigned',
  application: 'web',
  environment: null,
  slug: 'web',
  asset: 'web',
  target: 'home',
  runtime: 'kubernetes',
  environment_tier: 'prod',
  k8s_namespace: 'shop',
  state: 'active',
  safety_profile: 'managed_rollout',
  desired_revision: 1,
  health: 'healthy',
  rollout_frozen: false,
  drift: [],
  observed_at: '2026-12-01T10:00:00Z',
  digest_status: null,
  services: [service()],
  release_mode: 'approval',
  git: null,
  logs_url: null,
})

export const revision = maker<Schemas['Revision']>({
  id: 'r1',
  number: 1,
  runtime: 'kubernetes',
  safety_profile: 'managed_rollout',
  origin: 'user',
  git_commit: null,
  base_revision: null,
  manifests_input: 'image: r/api:1\n',
  inventory: [{ group: 'apps', kind: 'Deployment', name: 'api' }],
  rollout_timeout_seconds: 300,
  digest_poll: false,
  database_services: [],
  policy_result: { allowed: true, requires_approval: false, violations: [], approval_reasons: [] },
  created_by: 'u1',
  created_at: '2026-12-01T09:00:00Z',
})

export const rollout = maker<Schemas['RolloutStatus']>({ state: 'done', result: 'healthy', timeout_seconds: 300, rolled_back_to: null, workloads: [] })

export const workload = maker<Schemas['RolloutStatus']['workloads'][number]>({
  kind: 'Deployment',
  name: 'api',
  desired: 3,
  updated: 3,
  ready: 3,
  available: 3,
  reason: '',
})

export const deployment = maker<Schemas['Deployment']>({
  id: 'd1',
  namespace: 'shop',
  stack: 'web',
  action: 'apply',
  product: 'unassigned',
  application: 'web',
  environment: null,
  trigger: 'manual',
  release_mode: null,
  checks: null,
  scan_exception: null,
  revision: 1,
  runtime: 'kubernetes',
  safety_profile: 'managed_rollout',
  environment_tier: 'prod',
  status: 'succeeded',
  requested_by: 'u1',
  requested_by_name: 'Ann',
  approved_by: null,
  approved_by_name: null,
  grant_id: null,
  grant_bypass: null,
  reason: null,
  rollout: rollout(),
  started_at: '2026-12-01T10:00:00Z',
  finished_at: '2026-12-01T10:00:30Z',
  error: null,
})

/** A scan that found one vulnerability, which blocks the release. */
export const failedScan: Schemas['ReleaseCheck'] = {
  name: 'scan',
  status: 'failed',
  detail: '1 known vulnerability.',
  images: [{ image: 'r/api:1@sha256:abc', critical: 1, high: 0, medium: 0, low: 0, unknown: 0, blocking: 1 }],
}

/** A request for access that Bo made. */
export const grant = maker<Schemas['AccessGrant']>({
  fallback_required: false,
  product: 'unassigned',
  environment: null,
  id: 'agr_1',
  requester: 'u2',
  requester_name: 'Bo',
  approver_name: null,
  target: 'home',
  namespace: 'shop',
  environment_tier: 'prod',
  reason: 'Release 1.4 of web',
  ticket_ref: null,
  duration_minutes: 60,
  status: 'requested',
  starts_at: null,
  expires_at: null,
  approver_group: 'leads',
  approver: null,
  decided_at: null,
  decision_note: null,
  revoked_by: null,
  revoked_at: null,
  revoke_reason: null,
  created_at: '2026-12-01T09:00:00Z',
})

export const target = maker<Schemas['Target']>({
  id: 't1',
  name: 'home',
  kind: 'kubernetes',
  environment_tier: 'non-prod',
  kube_auth: 'in_cluster',
  kubeconfig_env: null,
  kubeconfig_path: null,
  kube_context: null,
  server_version: 'v1.37.0',
  reachable: true,
  sync: 'watching',
  last_error: null,
  last_seen_at: '2026-12-01T10:00:00Z',
})

export const auditEvent = maker<Schemas['AuditEvent']>({
  id: 1,
  at: '2026-12-01T10:00:00Z',
  actor_type: 'user',
  actor_id: 'u1',
  actor_display: 'Ann',
  auth_method: 'oidc',
  namespace: null,
  action: 'policy.update',
  target_type: null,
  target_id: null,
  outcome: 'success',
  details: {},
  request_id: null,
})

export const repository = maker<Schemas['GitStatus']>({
  enabled: true,
  web_url: 'https://git.test/tree/main',
  commit: 'abcdef1234567890',
  synced_at: '2026-12-01T10:00:00Z',
  error: null,
  items: [],
})

export const policy = maker<Schemas['PolicyRules']>({
  allowed_registries: [],
  allowed_k8s_namespaces: [],
  required_labels: [],
  protected_db_approval: true,
  allowed_safety_profiles: [],
  allowed_bind_prefixes: [],
  allow_privileged: false,
  allowed_products: [],
  block_severity: 'any',
})

/** The YAML of an app with two copies and one setting. */
export const MANIFEST = `apiVersion: apps/v1
kind: Deployment
metadata:
  name: api
spec:
  replicas: 2
  template:
    spec:
      containers:
      - image: r/api:1
        env:
        - name: GREETING
          value: hello
`
