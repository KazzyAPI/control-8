import { fireEvent, screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import type { Schemas } from '../api/client'
import { member, principal, product, user } from '../test/fixtures'
import type { World } from '../test/server'
import { field, fill, press, visit } from '../test/visit'

const bo = user({ id: 'u2', display_name: 'Bo' })
const cy = user({ id: 'u3', display_name: 'Cy' })

const world = (me: Schemas['Principal']): Partial<World> => ({
  me,
  products: [product({ owners: [user()] })],
  members: [
    { user: user(), role: 'admin', via: 'owner', group: null },
    { user: bo, role: 'operator', via: 'user', group: null },
    { user: cy, role: 'admin', via: 'user', group: null },
    { user: cy, role: 'viewer', via: 'group', group: 'devs' },
  ],
})

const removable = () => screen.queryAllByRole('button', { name: /^Remove / }).map((button) => button.getAttribute('aria-label'))

it('MEM-004: an admin of the product changes everybody but its admins and owners', async () => {
  await visit('/p/shop/team', world(member('admin', { id: 'u9' })))
  await screen.findByText('Group devs')
  expect(removable()).toEqual(['Remove Bo'])
  expect([...screen.getByLabelText<HTMLSelectElement>('Role of Bo').options].map(({ value }) => value)).toEqual(['viewer', 'operator'])
  expect(screen.queryByRole('button', { name: 'Change group' })).toBeNull()
})

it('MEM-004: the only owner changes everybody but themselves', async () => {
  const server = await visit('/p/shop/team', world(member('admin')), () => ({ status: 200, body: {} }))
  await screen.findByText('Group devs')
  expect(removable()).toEqual(['Remove Bo', 'Remove Cy'])
  fill('Role of Bo', 'admin')
  expect(await screen.findByText('Bo: can manage')).toBeTruthy()
  await press('Change group')
  fill('Group', '')
  await press('Save')
  expect(await screen.findByText('Saved')).toBeTruthy()
  expect(server.sent.map(({ method, path, body }) => [method, path, body])).toEqual([
    ['PUT', '/products/shop/members/u2', { role: 'admin' }],
    ['PATCH', '/products/shop', { approver_group: '' }],
  ])
})

it('MEM-004: a viewer sees the team and changes nothing', async () => {
  await visit('/p/shop/team', world(member('viewer', { id: 'u9' })))
  await screen.findByText('Group devs')
  expect(screen.queryByRole('button', { name: /Add|Remove|Change/ })).toBeNull()
})

it('somebody who has signed in once is found by name and added with a role', async () => {
  const server = await visit('/p/shop/team', { ...world(principal()), users: [bo, cy] }, () => ({ status: 200, body: {} }))
  await screen.findByText('Group devs')
  await press('Add a person')
  await press('Add')
  expect(await screen.findByText('Choose a person')).toBeTruthy()
  fireEvent.change(field('Name or email'), { target: { value: 'cy' } })
  fireEvent.click(await screen.findByRole('option', { name: /Cy/ }))
  fill('Role', 'owner')
  await press('Add')
  expect(await screen.findByText('Cy is an owner')).toBeTruthy()
  expect(server.sent[0]).toMatchObject({ method: 'POST', path: '/products/shop/owners', body: { user: 'u3' } })
})
