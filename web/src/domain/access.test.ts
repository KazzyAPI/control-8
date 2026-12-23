import { expect, it } from 'vitest'
import { grant, inMinutes, member, principal } from '../test/fixtures'
import { can, decidesAccess, mayRevoke, prodAccess, requestAccessPath, type Destination } from './access'

const nobody = principal({ global_admin: false })

it('D-166: a role counts only on its own product, and a namespace role only outside every product', () => {
  const omar = member('operator', { namespaces: [{ slug: 'legacy', role: 'admin' }] })
  expect(can(omar, 'operator', { product: 'shop' })).toBe(true)
  expect(can(omar, 'admin', { product: 'shop' })).toBe(false)
  expect(can(omar, 'viewer', { product: 'pay' })).toBe(false)
  expect(can(omar, 'admin', { product: 'unassigned', namespace: 'legacy' })).toBe(true)
  expect(can(omar, 'operator', { product: 'pay', namespace: 'legacy' })).toBe(false)
  expect(can(nobody, 'viewer', {})).toBe(false)
  expect(can(principal(), 'admin', { product: 'pay' })).toBe(true)
})

it('MEM-007: the approvers of the product decide on access; a global admin only when there are none', () => {
  const asked = grant({ product: 'shop', namespace: 'shop-prod' })
  expect(decidesAccess(principal({ global_admin: false, approver_for_products: ['shop'] }), asked)).toBe(true)
  const group = principal({ global_admin: false, approver_for: ['shop-prod'] })
  expect(decidesAccess(group, asked)).toBe(false)
  expect(decidesAccess(group, { ...asked, product: 'unassigned' })).toBe(true)
  expect(decidesAccess(principal(), asked)).toBe(false)
  expect(decidesAccess(principal(), { ...asked, fallback_required: true })).toBe(true)
})

it('GRT-024: a grant can be ended by who asked for it and by who decides on it, while there is something to end', () => {
  const active = grant({ product: 'shop', status: 'active' })
  expect(mayRevoke(principal({ id: 'u2', global_admin: false }), active)).toBe(true)
  expect(mayRevoke(principal({ global_admin: false, approver_for_products: ['shop'] }), active)).toBe(true)
  expect(mayRevoke(nobody, active)).toBe(false)
  expect(mayRevoke(principal(), { ...active, status: 'expired' })).toBe(false)
})

it('UI-016, UI-018: production needs an active grant for that very place, except on checks and in a break-glass session', () => {
  const to: Destination = { namespace: 'shop', target: 'home', environment_tier: 'prod', automatic: false }
  const mine = grant({ requester: 'u1', status: 'active', expires_at: inMinutes(5) })
  const state = (grants = [mine], place = to, me = principal()) => prodAccess(me, grants, place, Date.now()).state
  expect(state()).toBe('active')
  expect(state([{ ...mine, target: 'other' }])).toBe('none')
  expect(state([{ ...mine, requester: 'u2' }])).toBe('none')
  expect(state([{ ...mine, expires_at: inMinutes(-1) }])).toBe('none')
  expect(state([{ ...mine, status: 'requested' }])).toBe('pending')
  expect(state([], { ...to, automatic: true })).toBe('open')
  expect(state([], { ...to, environment_tier: 'non-prod' })).toBe('open')
  expect(state([], to, principal({ auth_method: 'break_glass' }))).toBe('bypass')
})

it('a link to the request form names the place', () => {
  expect(requestAccessPath({ namespace: 'shop-prod', target: 'home' })).toBe('/access/request?namespace=shop-prod&target=home')
})
