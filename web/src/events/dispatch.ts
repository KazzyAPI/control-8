import type { QueryClient, QueryKey } from '@tanstack/react-query'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'

type Payloads = {
  'stack.updated': Schemas['Stack']
  'stack.removed': queries.StackRef
  'revision.created': Schemas['Revision']
  'deployment.updated': Schemas['Deployment']
  'access_grant.updated': Schemas['AccessGrant']
  'audit.created': Schemas['AuditEvent']
  'target.status': Schemas['Target']
  'product.updated': Schemas['Product']
  'product.removed': Pick<Schemas['Product'], 'slug'>
  'application.updated': Schemas['Asset']
  'environment.updated': Schemas['Environment']
  'product_membership.updated': { product: string }
  reset: { reason: string }
  'session.ended': { reason: string }
}

/** The events the UI listens to. */
export type EventType = keyof Payloads

/** One message of the stream. Its type says what it carries (docs/specs/10-events.md). */
export type ServerEvent<K extends EventType = EventType> = {
  [P in K]: { type: P; at: string; namespace?: string | null; data: Payloads[P] }
}[K]

type Page<T> = { items: T[] }

/** Replaces an item in every cached list under the key. An item no list has yet goes in front, because lists start with the newest. */
function put<T>(client: QueryClient, queryKey: QueryKey, item: T, id: (item: T) => unknown) {
  client.setQueriesData<Page<T>>({ queryKey }, (page) => {
    if (!Array.isArray(page?.items)) return page
    const known = page.items.some((other) => id(other) === id(item))
    return { ...page, items: known ? page.items.map((other) => (id(other) === id(item) ? item : other)) : [item, ...page.items] }
  })
}

const refetch = (client: QueryClient, ...keys: QueryKey[]) => keys.forEach((queryKey) => void client.invalidateQueries({ queryKey }))

/** What each event does to the cache (UI-020). Data an event does not carry in full is read again. */
const HANDLERS: { [K in EventType]: (client: QueryClient, event: ServerEvent<K>) => void } = {
  'stack.updated': (client, { data }) => {
    client.setQueryData(queries.stack(data).queryKey, data)
    put(client, queries.inventory.queryKey, data, (stack) => stack.id)
    if (data.git) refetch(client, queries.gitops.queryKey)
  },
  'stack.removed': (client, { data }) => {
    client.removeQueries({ queryKey: queries.stack(data).queryKey })
    client.setQueryData(queries.inventory.queryKey, (page) =>
      page && { ...page, items: page.items.filter((stack) => stack.namespace !== data.namespace || stack.slug !== data.slug) })
  },
  'revision.created': (client, { namespace }) => refetch(client, ['revisions', namespace]),
  'deployment.updated': (client, { data }) => {
    client.setQueryData(queries.deployment(data.id).queryKey, data)
    put(client, ['deployments', data.namespace, data.stack], data, (deployment) => deployment.id)
    const current = client.getQueryData(queries.currentDeployments.queryKey)
    if (current?.items.some((deployment) => deployment.id === data.id)) put(client, queries.currentDeployments.queryKey, data, (deployment) => deployment.id)
    else refetch(client, queries.currentDeployments.queryKey)
  },
  'access_grant.updated': (client, { data }) => {
    put(client, ['grants'], data, (grant) => grant.id)
    refetch(client, queries.me.queryKey)
  },
  'audit.created': (client, { data }) => {
    put(client, ['audit'], data, (entry) => entry.id)
    if (data.auth_method === 'break_glass' && data.action.startsWith('auth.')) refetch(client, queries.me.queryKey)
  },
  'target.status': (client, { data }) => put(client, queries.targets.queryKey, data, (target) => target.name),
  'product.updated': (client) => refetch(client, queries.products.queryKey),
  'product.removed': (client) => refetch(client, queries.products.queryKey),
  'application.updated': (client) => refetch(client, queries.products.queryKey, ['applications'], ['assets'], ['asset']),
  'environment.updated': (client) => refetch(client, ['environments']),
  'product_membership.updated': (client) => refetch(client, queries.me.queryKey, queries.products.queryKey, ['members']),
  reset: (client) => refetch(client, []),
  'session.ended': () => {},
}

export const EVENT_TYPES = Object.keys(HANDLERS) as EventType[]

/** Brings the cache up to date with what just happened on the server. */
export function applyEvent<K extends EventType>(client: QueryClient, event: ServerEvent<K>) {
  HANDLERS[event.type](client, event)
}
