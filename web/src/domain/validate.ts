import type { Schemas } from '../api/client'

const SLUG = /^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$/

export const slugError = (slug: string, what = 'Slug') => (SLUG.test(slug) ? null : `${what} must be lowercase letters, digits and dashes`)

export const requiredError = (text: string, what: string) => (text.trim() ? null : `${what} is required`)

/** The short name that a name is recorded as. */
export const slugOf = (name: string) =>
  name.trim().toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+/, '').slice(0, 32).replace(/-+$/, '')

/** The lines of a text field that say something. */
export const linesOf = (text: string) => text.split('\n').map((line) => line.trim()).filter(Boolean)

/** A request for production access as it is typed in. */
export type GrantForm = { namespace: string; target: string; reason: string; ticket_ref: string; minutes: number }

/** The limits of docs/specs/09-prod-access-grants.md. The longest duration is a setting, so the server checks that one. */
export function grantError({ namespace, target, reason, ticket_ref, minutes }: GrantForm) {
  if (!namespace || !target) return 'Choose a namespace and a target'
  if (reason.trim().length < 10 || reason.length > 500) return 'Reason must be 10 to 500 characters'
  if (ticket_ref.length > 100) return 'Ticket reference is at most 100 characters'
  return minutesError(minutes)
}

/** An approver may shorten a grant, never lengthen it (GRT-025). */
export function minutesError(minutes: number, requested = Infinity) {
  if (!Number.isInteger(minutes) || minutes < 15) return 'Duration must be at least 15 minutes'
  return minutes > requested ? 'Duration cannot be longer than requested' : null
}

/** What somebody confirms before a deploy. */
export type DeployForm = { picked: string; typed: string; accepted: boolean }

/** The right profile, the namespace typed out for production, and a tick where nothing rolls back (UI-013). */
export function deployError(
  { picked, typed, accepted }: DeployForm,
  { profile, tier, namespace }: { profile: Schemas['SafetyProfile']; tier: Schemas['EnvironmentTier']; namespace: string },
) {
  if (!picked) return 'Choose the safety profile of this revision'
  if (picked !== profile) return 'The chosen profile does not match this revision'
  if (tier === 'prod' && typed !== namespace) return `Type "${namespace}" to confirm the production deploy`
  return profile === 'as_is' && !accepted ? 'Confirm that there is no automatic rollback' : null
}

/** A new revision as it is typed in. */
export type RevisionForm = { profile: string; manifests: string; timeout: string; digests: boolean; databases: string }

export function revisionError({ profile, manifests, timeout, digests }: RevisionForm) {
  if (!profile) return 'Choose a safety profile'
  if (!manifests.trim()) return 'Manifests are required'
  if (timeout && !/^[1-9]\d*$/.test(timeout)) return 'Rollout timeout must be a positive number of seconds'
  return digests && profile !== 'managed_rollout' ? 'Following image digests needs the managed rollout profile' : null
}
