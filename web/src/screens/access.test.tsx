import { screen, waitFor, within } from '@testing-library/react'
import { expect, it } from 'vitest'
import { deployment, grant, inMinutes, member, namespace, principal } from '../test/fixtures'
import { refusal } from '../test/server'
import { button, fill, press, visit } from '../test/visit'

const approver = principal({ global_admin: false, approver_for: ['shop'] })

it('GRT-020, GRT-025: requests appear live, an approver may only shorten them, and what is decided leaves', async () => {
  const theirs = grant()
  const server = await visit('/approvals', { me: approver, grants: [grant({ id: 'agr_own', requester: 'u1', requester_name: 'Ann' })] }, (_, world) => {
    world.grants = [{ ...theirs, status: 'active' }]
    return { status: 200, body: world.grants[0] }
  })
  expect(await screen.findByText('Your own request: someone else decides.')).toBeTruthy()
  expect(screen.queryByRole('button', { name: /Approve/ })).toBeNull()

  server.emit('access_grant.updated', theirs, 'shop')
  expect(await screen.findByRole('button', { name: 'Approve Bo for shop' })).toBeTruthy()
  fill('Minutes', '90')
  await press('Approve Bo for shop')
  expect(await screen.findByText('Duration cannot be longer than requested')).toBeTruthy()
  expect(server.sent).toEqual([])
  fill('Minutes', '30')
  await press('Approve Bo for shop')
  await waitFor(() => expect(screen.queryByRole('button', { name: 'Approve Bo for shop' })).toBeNull())
  expect(server.sent[0]).toMatchObject({ path: '/access-grants/agr_1/approve', body: { duration_minutes: 30 } })
})

it('GRT-020: a denial needs a note', async () => {
  const server = await visit('/approvals', { me: approver, grants: [grant()] }, () => ({ status: 200, body: grant({ status: 'denied' }) }))
  await screen.findByText('Release 1.4 of web')
  await press('Deny Bo for shop')
  expect(await screen.findByText('A note is required')).toBeTruthy()
  fill('Note', 'no ticket')
  await press('Deny Bo for shop')
  expect(await screen.findByText('Grant denied')).toBeTruthy()
  expect(server.sent.map(({ body }) => body)).toEqual([{ note: 'no ticket' }])
})

it('AUTH-013: a break-glass session cannot decide on access', async () => {
  await visit('/approvals', { me: principal({ auth_method: 'break_glass' }), grants: [grant()] })
  expect(await screen.findByText('Break-glass sessions cannot approve grants.')).toBeTruthy()
  expect(screen.queryByRole('button', { name: /Approve|Deny/ })).toBeNull()
})

it('UI-060: releases that wait are listed for the admins of the product, and counted in the menu', async () => {
  const waiting = deployment({ status: 'pending_approval', product: 'shop', namespace: 'shop-prod', stack: 'cart', requested_by: 'u2', requested_by_name: 'Bo' })
  await visit('/approvals', { me: member('admin'), deployments: [waiting] }, () => ({ status: 200, body: waiting }))
  expect(await screen.findByRole('button', { name: 'Approve cart to shop-prod' })).toBeTruthy()
  await press('Reject cart to shop-prod')
  await press('Reject')
  expect(await screen.findByText('Reason is required')).toBeTruthy()
  await press('Close dialog')
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  await press('Open menu, something is waiting for you')
  expect(screen.getByRole('link', { name: 'Approvals 1 waiting' })).toBeTruthy()
})

it('UI-016, D-166: an operator asks for their own production environments without seeing any namespace', async () => {
  const server = await visit('/access/request?namespace=shop-prod', { me: member('operator') }, () => ({ status: 201, body: grant({ requester: 'u1' }) }))
  expect((await screen.findAllByRole('option')).map((option) => option.textContent)).toEqual(['Shop: prod'])
  fill('Reason', 'too short')
  await press('Request access')
  expect(await screen.findByText('Reason must be 10 to 500 characters')).toBeTruthy()
  fill('Reason', 'Release 1.4 of cart')
  await press('Request access')
  expect(await screen.findByRole('heading', { name: 'My production access' })).toBeTruthy()
  expect(server.sent[0].body).toEqual({ product: 'shop', namespace: 'shop-prod', target: 'home', reason: 'Release 1.4 of cart', duration_minutes: 60 })
})

it('UI-016: a viewer has nothing to ask for, and outside products a production namespace is a place of its own', async () => {
  await visit('/access/request', { me: member('viewer') })
  expect(await screen.findByText(/nothing to request/)).toBeTruthy()
})

it('UI-016: outside every product the production namespaces are the places', async () => {
  await visit('/access/request', { environments: [], namespaces: [namespace({ environment_tier: 'prod' }), namespace({ id: 'n2', slug: 'dev', display_name: 'Dev' })] })
  expect((await screen.findAllByRole('option')).map((option) => option.textContent)).toEqual(['Shop on home'])
})

it('UI-016: only live grants count down, and an ended one leaves the list by itself', async () => {
  const live = grant({ status: 'active', expires_at: inMinutes(52) })
  await visit('/access/active', { grants: [live, { ...live, id: 'agr_2', namespace: 'pay', expires_at: inMinutes(1.2 / 60) }, { ...live, id: 'agr_3', expires_at: inMinutes(-1) }] })
  expect(await screen.findAllByRole('timer')).toHaveLength(2)
  expect(screen.getByText(/52 min left/)).toBeTruthy()
  await waitFor(() => expect(screen.getAllByRole('timer')).toHaveLength(1), { timeout: 4000 })
})

it('GRT-024: an approver of the product ends access with a reason, and a refusal is shown', async () => {
  const live = grant({ product: 'shop', namespace: 'shop-prod', status: 'active', expires_at: inMinutes(52) })
  const me = principal({ global_admin: false, approver_for_products: ['shop'] })
  const server = await visit('/access/active', { me, grants: [live] }, () => refusal(409, { title: 'Conflict', detail: 'It ended already', code: 'invalid_state' }))
  await screen.findByRole('timer')
  await press('Revoke access for shop-prod on home')
  fill('Reason', 'done early')
  await press('Revoke')
  const alert = await screen.findByText('Conflict: It ended already (invalid_state)')
  expect(alert.closest('[role=alert]')).not.toBeNull()
  expect(within(screen.getByRole('dialog')).getByLabelText<HTMLInputElement>('Reason').value).toBe('done early')
  expect(server.sent[0]).toMatchObject({ path: '/access-grants/agr_1/revoke', body: { reason: 'done early' } })
  expect(button('Revoke')).toBeTruthy()
})
