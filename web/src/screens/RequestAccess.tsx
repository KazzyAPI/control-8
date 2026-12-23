import Box from '@mui/material/Box'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { Form, Loading, Notice, Page, SectionCard, SelectInput, TextInput } from '../components/ui'
import { can } from '../domain/access'
import { grantError } from '../domain/validate'
import { useAct } from '../hooks/useAct'
import { useAllEnvironments } from '../hooks/useAllEnvironments'
import { useSession } from '../hooks/useSession'

/** Somewhere that a release needs access for. Outside a product the server finds the product itself. */
type Place = { product?: string; namespace: string; target: string; text: string }

/** Every production place the person can release to: those of their products first, then namespaces outside every product (UI-016). */
function usePlaces(): Place[] | undefined {
  const me = useSession()
  const environments = useAllEnvironments()
  const { data: namespaces } = useQuery(queries.namespaces)
  const { data: targets } = useQuery(queries.targets)
  if (!environments || !namespaces || !targets) return undefined
  const taken = new Set(environments.map(({ environment }) => environment.namespace))
  return [
    ...environments
      .filter(({ product, environment }) => environment.effective_tier === 'prod' && can(me, 'operator', { product: product.slug }))
      .map(({ product, environment: { name, namespace, target } }) => ({ product: product.slug, namespace, target, text: `${product.name}: ${name}` })),
    ...namespaces.items
      .filter(({ slug }) => !taken.has(slug) && can(me, 'operator', { namespace: slug }))
      .flatMap((namespace) =>
        targets.items
          .filter((target) => namespace.environment_tier === 'prod' || target.environment_tier === 'prod')
          .map(({ name }) => ({ namespace: namespace.slug, target: name, text: `${namespace.display_name || namespace.slug} on ${name}` })),
      ),
  ]
}

const TITLE = 'Request access'

/** Asks for time-boxed access to release to production. */
export function RequestAccess() {
  const places = usePlaces()
  if (!places) {
    return (
      <Page title={TITLE}>
        <Loading />
      </Page>
    )
  }
  if (!places.length) {
    return (
      <Page title={TITLE}>
        <Notice>There is no production environment that you can release to, so there is nothing to request.</Notice>
      </Page>
    )
  }
  return (
    <Page title={TITLE} subtitle="Time-boxed access to release to production. Someone else approves it.">
      <RequestForm places={places} />
    </Page>
  )
}

function RequestForm({ places }: { places: Place[] }) {
  const [query] = useSearchParams()
  const act = useAct()
  const navigate = useNavigate()
  const wanted = places.findIndex(({ namespace, target }) => namespace === query.get('namespace') && [target, '', null].includes(query.get('target')))
  const [index, setIndex] = useState(Math.max(wanted, 0))
  const [reason, setReason] = useState('')
  const [duration, setDuration] = useState('60')
  const [start, setStart] = useState('')
  const [ticket, setTicket] = useState('')
  const { product, namespace, target } = places[index]
  const minutes = Number(duration)

  const send = () =>
    act(
      commands.requestGrant({
        product,
        namespace,
        target,
        reason: reason.trim(),
        duration_minutes: minutes,
        ticket_ref: ticket.trim() || undefined,
        starts_at: start ? new Date(start).toISOString() : undefined,
      }),
      { done: 'Access requested', refresh: [['grants']], next: () => navigate('/access') },
    )

  return (
    <Box sx={{ maxWidth: 760 }}>
      <SectionCard title="What for" icon="key">
        <Form
          label="Request prod access"
          submit="Request access"
          error={grantError({ namespace, target, reason, ticket_ref: ticket, minutes })}
          onSubmit={send}
        >
          <SelectInput
            label="Environment"
            value={String(index)}
            options={places.map(({ text }, at) => ({ value: String(at), text }))}
            onChange={(at) => setIndex(Number(at))}
          />
          <TextInput label="Reason" hint="10 to 500 characters. The approver reads it." lines={2} value={reason} onChange={setReason} />
          <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: { sm: 'repeat(3, 1fr)' } }}>
            <TextInput label="Duration in minutes" hint="Approvers may shorten it." type="number" value={duration} onChange={setDuration} />
            <TextInput label="Start (optional)" hint="Within 7 days." type="datetime-local" value={start} onChange={setStart} />
            <TextInput label="Ticket reference (optional)" value={ticket} onChange={setTicket} />
          </Box>
        </Form>
      </SectionCard>
    </Box>
  )
}
