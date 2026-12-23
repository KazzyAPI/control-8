import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { moment } from '../domain/time'
import { Loaded } from './Loaded'
import { EmptyState, Row, StatusBadge, Tag, Timeline, usePages } from './ui'

type AuditEvent = Schemas['AuditEvent']

const PAGE = 25

/** One event: what, how it went, who, where and when. */
const Entry = ({ event }: { event: AuditEvent }) => (
  <Row>
    <Typography component="strong" sx={{ fontWeight: 500, overflowWrap: 'anywhere' }}>
      {event.action}
    </Typography>
    <StatusBadge status={event.outcome} />
    <span>{event.actor_display ?? event.actor_id ?? 'Control 8'}</span>
    {event.namespace && <Tag label={event.namespace} />}
    {event.target_type && (
      <Typography component="code" sx={{ overflowWrap: 'anywhere' }}>
        {event.target_type}/{event.target_id}
      </Typography>
    )}
    <Typography component="time" dateTime={event.at} color="textSecondary" sx={{ ml: { md: 'auto' } }}>
      {moment(event.at)}
    </Typography>
  </Row>
)

/** Audit events, newest first, a page at a time. */
export function AuditList({ events, hint }: { events: AuditEvent[]; hint: string }) {
  const { shown, pager } = usePages(events, PAGE)
  if (!events.length) return <EmptyState icon="audit" hint={hint}>No audit events</EmptyState>
  return (
    <>
      <Timeline
        label="Audit events"
        items={shown.map((event) => ({ id: event.id, tone: event.outcome === 'success' ? 'success' : 'error', content: <Entry event={event} /> }))}
      />
      {pager}
    </>
  )
}

/** What happened in one namespace. Live events reach every audit list, so those of other namespaces are left out here. */
export function NamespaceAudit({ namespace }: { namespace: string }) {
  const query = useQuery(queries.audit({ ...queries.NO_FILTER, namespace }))
  return (
    <Loaded query={query}>
      {({ items }) => <AuditList events={items.filter((event) => event.namespace === namespace)} hint="Actions in this namespace are recorded here." />}
    </Loaded>
  )
}
