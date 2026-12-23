import { expect, it } from 'vitest'
import { deployError, grantError, linesOf, minutesError, revisionError, slugError, slugOf, type DeployForm, type GrantForm, type RevisionForm } from './validate'

it('UI-013: a deploy needs the profile, the typed namespace in production, and a tick where nothing rolls back', () => {
  const form: DeployForm = { picked: 'managed_rollout', typed: 'shop', accepted: false }
  const to = { profile: 'managed_rollout', tier: 'prod', namespace: 'shop' } as const
  expect(deployError(form, to)).toBeNull()
  expect(deployError({ ...form, picked: '' }, to)).toMatch(/Choose/)
  expect(deployError({ ...form, picked: 'as_is' }, to)).toMatch(/does not match/)
  expect(deployError({ ...form, typed: 'sho' }, to)).toMatch(/Type "shop"/)
  expect(deployError({ ...form, typed: '' }, { ...to, tier: 'non-prod' })).toBeNull()
  const asIs = { ...form, picked: 'as_is' }
  expect(deployError(asIs, { ...to, profile: 'as_is' })).toMatch(/automatic rollback/)
  expect(deployError({ ...asIs, accepted: true }, { ...to, profile: 'as_is' })).toBeNull()
})

it('GRT-010: the limits of a request for access', () => {
  const form: GrantForm = { namespace: 'shop', target: 'home', reason: 'Release 1.4 of shop', ticket_ref: '', minutes: 60 }
  expect(grantError(form)).toBeNull()
  expect(grantError({ ...form, reason: 'short' })).toMatch(/10 to 500/)
  expect(grantError({ ...form, reason: 'x'.repeat(501) })).toMatch(/10 to 500/)
  expect(grantError({ ...form, ticket_ref: 'x'.repeat(101) })).toMatch(/Ticket/)
  expect(grantError({ ...form, minutes: 14 })).toMatch(/15/)
  expect(grantError({ ...form, namespace: '' })).toMatch(/Choose/)
})

it('GRT-025: an approver may shorten, never lengthen', () => {
  expect(minutesError(30, 60)).toBeNull()
  expect(minutesError(60, 60)).toBeNull()
  expect(minutesError(61, 60)).toMatch(/longer/)
  expect(minutesError(5, 60)).toMatch(/15/)
  expect(minutesError(NaN)).toMatch(/15/)
})

it('a revision needs a profile and manifests', () => {
  const form: RevisionForm = { profile: 'as_is', manifests: 'kind: Pod', timeout: '', digests: false, databases: '' }
  expect(revisionError(form)).toBeNull()
  expect(revisionError({ ...form, profile: '' })).toMatch(/profile/)
  expect(revisionError({ ...form, manifests: ' ' })).toMatch(/Manifests/)
  expect(revisionError({ ...form, timeout: '0' })).toMatch(/timeout/)
  expect(revisionError({ ...form, digests: true })).toMatch(/managed/)
})

it('a slug comes from a name and always fits', () => {
  expect(slugOf('Shop API')).toBe('shop-api')
  expect(slugOf('  --My "Cart"!  ')).toBe('my-cart')
  expect(slugOf(`${'a'.repeat(31)} b`)).toBe('a'.repeat(31))
  expect(slugError('shop-1')).toBeNull()
  for (const wrong of ['Shop', '', '-a', 'a-', 'a'.repeat(33)]) expect(slugError(wrong)).not.toBeNull()
  expect(linesOf(' a \n\n b')).toEqual(['a', 'b'])
})
