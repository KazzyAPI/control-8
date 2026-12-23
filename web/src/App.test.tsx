import { act, screen, waitFor, within } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import type { Schemas } from './api/client'
import { navGroups } from './components/Nav'
import { auditEvent, grant, inMinutes, member, principal } from './test/fixtures'
import { FakeServer, FakeStream } from './test/server'
import { press, visit } from './test/visit'

afterEach(() => vi.useRealTimers())

const stream = () => [...FakeStream.open][0]

it('UI-060: the menu holds only what this person can use', () => {
  const items = (me: Schemas['Principal'], product?: Parameters<typeof navGroups>[2]) => navGroups(me, 0, product).flatMap((group) => group.items.map(({ text }) => text))
  const shop = { slug: 'shop', name: 'Shop', section: 'apps' } as const
  const nobody = principal({ global_admin: false })
  expect(items(nobody)).toEqual(['Products'])
  expect(items(member('viewer'), shop)).toEqual(['Products', 'Apps', 'Environments', 'Team'])
  expect(items(member('operator'), shop)).toEqual(['Products', 'Apps', 'Environments', 'Team', 'Add an app', 'My production access'])
  expect(items({ ...nobody, approver_for_products: ['shop'] })).toEqual(['Products', 'Approvals'])
  expect(items(principal())).toEqual(['Products', 'Approvals', 'My production access', 'Setup', 'People', 'Policy', 'Clusters', 'All production access', 'Audit'])
})

it('the menu opens on a small screen, marks the current page, and closes on the way', async () => {
  await visit('/p/shop/environments')
  await press('Open menu')
  const menu = within(await screen.findByRole('dialog', { name: 'Menu' }))
  expect(menu.getByRole('link', { name: 'Environments' }).getAttribute('aria-current')).toBe('page')
  act(() => menu.getByRole('link', { name: 'Audit' }).click())
  expect(await screen.findByRole('heading', { name: 'Audit', level: 1 })).toBeTruthy()
  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
})

it('UI-023: a lost connection says so, reads everything again once it is back, and can be tried by hand', async () => {
  vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'], shouldAdvanceTime: true })
  const server = await visit('/')
  expect(await screen.findByText('Connected')).toBeTruthy()
  act(() => stream().drop())
  expect(screen.getByText('Reconnecting…')).toBeTruthy()
  act(() => vi.advanceTimersByTime(6000))
  expect(screen.getByText(/Live updates paused/)).toBeTruthy()
  act(() => vi.advanceTimersByTime(30_000))
  expect(screen.getByText('Offline')).toBeTruthy()
  server.world.products = [{ ...server.world.products[0], name: 'Store' }]
  await press('Retry now')
  vi.useRealTimers()
  expect(await screen.findByText('Connected')).toBeTruthy()
  expect(await screen.findByText('Store')).toBeTruthy()
})

it('UI-021: a stream that the browser gave up on continues after the last event', async () => {
  await visit('/')
  await screen.findByText('Connected')
  const first = stream()
  act(() => {
    first.dispatchEvent(new MessageEvent('target.status', { data: JSON.stringify({ type: 'target.status', data: { name: 'home' } }), lastEventId: '42' }))
    first.drop(true)
  })
  await waitFor(() => expect(stream()?.url).toBe('/api/v1/events?last_event_id=42'), { timeout: 4000 })
})

it('UI-020: a tab that nobody sees lets go of the stream, and reads everything again when it is shown', async () => {
  const server = await visit('/')
  await screen.findByText('Connected')
  const visibility = vi.spyOn(document, 'visibilityState', 'get')
  const turn = (state: DocumentVisibilityState) =>
    act(() => {
      visibility.mockReturnValue(state)
      document.dispatchEvent(new Event('visibilitychange'))
    })
  turn('hidden')
  expect(FakeStream.open.size).toBe(0)
  server.world.products = [{ ...server.world.products[0], name: 'Store' }]
  turn('visible')
  expect(await screen.findByText('Store')).toBeTruthy()
  expect(screen.getByText('Connected')).toBeTruthy()
  expect([...FakeStream.open].map(({ url }) => url)).toEqual(['/api/v1/events'])
  visibility.mockRestore()
})

it('UI-020: a refused stream asks at once who is signed in, not only when it is back', async () => {
  const server = await visit('/')
  await screen.findByText('Connected')
  server.world.me = principal({ display_name: 'Somebody else' })
  act(() => stream().drop(true))
  expect(await screen.findByRole('button', { name: /Somebody else/ })).toBeTruthy()
  expect(FakeStream.open.size).toBe(0)
})

it('UI-025: an ended session leaves only the way to sign in again', async () => {
  const server = await visit('/')
  act(() => server.emit('session.ended', { reason: 'expired' }))
  const dialog = within(await screen.findByRole('alertdialog', { name: 'Your session ended' }))
  expect(dialog.getByRole('link', { name: 'Log in' }).getAttribute('href')).toBe('/login')
  expect(FakeStream.open.size).toBe(0)
})

it('UI-031: production access that starts is said to people who cannot see the screen', async () => {
  const server = await visit('/')
  const mine = grant({ requester: 'u1', status: 'active', expires_at: inMinutes(30) })
  server.world.me = principal({ active_grants: [mine] })
  act(() => server.emit('access_grant.updated', mine))
  expect(await screen.findByText('Prod access granted')).toBeTruthy()
})

it('UI-018: a break-glass session is marked on every page', async () => {
  await visit('/', { me: principal({ auth_method: 'break_glass', display_name: 'Break-glass admin' }) })
  expect(screen.getByText('Break-glass session')).toBeTruthy()
})

it('AUTH-014: every global admin is told about an open break-glass session, until it ends', async () => {
  const server = await visit('/')
  expect(screen.queryByText(/break-glass session is open/)).toBeNull()
  server.world.me = principal({ break_glass_until: inMinutes(60) })
  act(() => server.emit('audit.created', auditEvent({ action: 'auth.break_glass', auth_method: 'break_glass' })))
  expect(await screen.findByText(/break-glass session is open/)).toBeTruthy()
  server.world.me = principal()
  act(() => server.emit('audit.created', auditEvent({ id: 2, action: 'auth.logout', auth_method: 'break_glass' })))
  await waitFor(() => expect(screen.queryByText(/break-glass session is open/)).toBeNull())
})

it('a page that breaks says so and leaves the menu alone', async () => {
  const report = vi.spyOn(console, 'error').mockImplementation(() => {})
  await visit('/p/shop', { stacks: new FakeServer().world.stacks.map((it) => ({ ...it, services: null as never })) })
  expect(await screen.findByRole('heading', { name: 'This page broke' })).toBeTruthy()
  expect(screen.getByRole('button', { name: 'Open menu' })).toBeTruthy()
  report.mockRestore()
})

it.each([
  ['/admin', 'Setup'],
  ['/access/approvals', 'Approvals'],
  ['/repository', 'Products'],
  ['/nope', 'Not found'],
  ['/p/none', 'none'],
])('old and wrong addresses lead somewhere: %s', async (path, title) => {
  await visit(path)
  expect(await screen.findByRole('heading', { name: title, level: 1 })).toBeTruthy()
})
