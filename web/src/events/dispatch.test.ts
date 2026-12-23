import { QueryClient } from '@tanstack/react-query'
import { beforeEach, expect, it } from 'vitest'
import * as queries from '../api/queries'
import { auditEvent, deployment, grant, principal, revision, stack, target } from '../test/fixtures'
import { applyEvent, type EventType, type ServerEvent } from './dispatch'

let client = new QueryClient()
beforeEach(() => {
  client = new QueryClient()
})

const list = <T>(...items: T[]) => ({ items, next_cursor: null })
const send = <K extends EventType>(type: K, data: ServerEvent<K>['data'], namespace: string | null = 'shop') =>
  applyEvent(client, { type, at: '2026-01-01T00:00:00Z', namespace, data } as ServerEvent<K>)
const stale = (key: readonly unknown[]) => client.getQueryState(key)?.isInvalidated

it('UI-020: a stack reaches its page and the list, new ones in front', () => {
  client.setQueryData(queries.inventory.queryKey, list(stack({ health: 'progressing' }), stack({ id: 's2', slug: 'db' })))
  send('stack.updated', stack())
  send('stack.updated', stack({ id: 's3', slug: 'new' }))
  expect(client.getQueryData(queries.stack(stack()).queryKey)).toEqual(stack())
  expect(client.getQueryData(queries.inventory.queryKey)?.items.map(({ slug, health }) => `${slug} ${health}`)).toEqual(['new healthy', 'web healthy', 'db healthy'])
})

it('UI-020: a stack that is gone leaves both', () => {
  client.setQueryData(queries.stack(stack()).queryKey, stack())
  client.setQueryData(queries.inventory.queryKey, list(stack()))
  send('stack.removed', { namespace: 'shop', slug: 'web' })
  expect(client.getQueryData(queries.stack(stack()).queryKey)).toBeUndefined()
  expect(client.getQueryData(queries.inventory.queryKey)?.items).toEqual([])
})

it('UI-020: a revision is read again, because the event does not carry its text', () => {
  const key = queries.revisions(stack()).queryKey
  client.setQueryData(key, list(revision()))
  send('revision.created', revision({ number: 2 }))
  expect(stale(key)).toBe(true)
})

it('UI-020, API-010: a deployment reaches its page, its stack and the newest of each stack', () => {
  const running = deployment({ status: 'running' })
  client.setQueryData(queries.deployments(stack()).queryKey, list(deployment({ status: 'queued' })))
  client.setQueryData(queries.currentDeployments.queryKey, list(deployment({ status: 'queued' })))
  send('deployment.updated', running)
  expect(client.getQueryData(queries.deployment('d1').queryKey)).toEqual(running)
  expect(client.getQueryData(queries.deployments(stack()).queryKey)?.items).toEqual([running])
  expect(client.getQueryData(queries.currentDeployments.queryKey)?.items).toEqual([running])
  send('deployment.updated', deployment({ id: 'd2' }))
  expect(stale(queries.currentDeployments.queryKey)).toBe(true)
})

it('UI-020: a grant reaches the list, and the session is read again', () => {
  client.setQueryData(queries.grants.queryKey, { items: [], next_cursor: null })
  client.setQueryData(queries.me.queryKey, principal())
  send('access_grant.updated', grant({ status: 'active' }))
  expect(client.getQueryData(queries.grants.queryKey)?.items).toHaveLength(1)
  expect(stale(queries.me.queryKey)).toBe(true)
})

it('UI-020: an audit event goes on top, and a cluster is known by its name', () => {
  const audit = queries.audit(queries.NO_FILTER).queryKey
  client.setQueryData(audit, list(auditEvent()))
  client.setQueryData(queries.targets.queryKey, list(target({ reachable: false })))
  send('audit.created', auditEvent({ id: 2 }))
  send('target.status', target(), null)
  expect(client.getQueryData(audit)?.items.map(({ id }) => id)).toEqual([2, 1])
  expect(client.getQueryData(queries.targets.queryKey)?.items).toEqual([target()])
})

it('UI-021: a reset reads everything again, and the end of a session nothing', () => {
  client.setQueryData(['a'], 1)
  send('session.ended', { reason: 'expired' }, null)
  expect(stale(['a'])).toBe(false)
  send('reset', { reason: 'buffer' }, null)
  expect(stale(['a'])).toBe(true)
})
