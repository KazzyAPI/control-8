import type { Schemas } from '../api/client'
import { remaining } from './time'

type Principal = Schemas['Principal']
type Grant = Schemas['AccessGrant']
type Role = Schemas['Role']

/** The built-in product of apps that belong to no other. */
export const UNASSIGNED = 'unassigned'

const RANK: Role[] = ['viewer', 'operator', 'admin', 'global_admin']

/** A product, or a namespace for apps outside every product. */
export type Scope = { product?: string | null; namespace?: string | null }

const real = (product?: string | null): product is string => !!product && product !== UNASSIGNED

/**
 * Whether somebody has at least a role in a product, or in a namespace for apps outside every product. The server decides; this only
 * keeps buttons that it would refuse off the screen (D-166).
 */
export function can(me: Principal, min: Role, { product, namespace }: Scope) {
  if (me.global_admin) return true
  const role = real(product)
    ? me.memberships.find((membership) => membership.product === product)?.role
    : me.namespaces.find((at) => at.slug === namespace)?.role
  return !!role && RANK.indexOf(role) >= RANK.indexOf(min)
}

/** Owners and the approver group of a product decide on access to it; outside a product it is the group of the namespace (MEM-007). */
export function decidesAccess(me: Principal, grant: Pick<Grant, 'product' | 'namespace' | 'fallback_required'>) {
  if (real(grant.product)) return me.approver_for_products.includes(grant.product) || (me.global_admin && grant.fallback_required)
  return me.approver_for.includes(grant.namespace) || me.global_admin
}

/** Whether somebody approves anything at all. */
export const approves = (me: Principal) => me.approver_for.length > 0 || me.approver_for_products.length > 0

/** Whether a grant can still be ended, and by this person: it is theirs, or they decide on it (GRT-024). */
export const mayRevoke = (me: Principal, grant: Grant) =>
  ['requested', 'approved', 'active'].includes(grant.status) && (grant.requester === me.id || me.global_admin || decidesAccess(me, grant))

/** How somebody stands towards releasing to a place: `open` needs no access, `bypass` is a break-glass session. */
export type AccessState = 'open' | 'bypass' | 'active' | 'pending' | 'none'

/** Where a release goes. `automatic` releases there on checks alone, without a grant (D-158). */
export type Destination = { namespace: string; target: string; environment_tier: Schemas['EnvironmentTier']; automatic: boolean }

/** The production access of somebody to a place, and the grant behind it (UI-016, UI-018). */
export function prodAccess(me: Principal, grants: Grant[], to: Destination, now: number): { state: AccessState; grant?: Grant } {
  if (to.environment_tier !== 'prod' || to.automatic) return { state: 'open' }
  if (me.auth_method === 'break_glass') return { state: 'bypass' }
  const mine = grants.filter((grant) => grant.requester === me.id && grant.namespace === to.namespace && grant.target === to.target)
  const active = mine.find((grant) => grant.status === 'active' && remaining(grant.expires_at, now))
  if (active) return { state: 'active', grant: active }
  return { state: mine.some((grant) => grant.status === 'requested') ? 'pending' : 'none' }
}

/** Where to ask for access to a place. */
export const requestAccessPath = ({ namespace, target }: { namespace?: string; target?: string }) =>
  `/access/request?${new URLSearchParams({ namespace: namespace ?? '', target: target ?? '' })}`
