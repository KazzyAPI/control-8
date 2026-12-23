import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import Link from '@mui/material/Link'
import { useQuery } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { DeploymentDecision } from '../components/DeploymentDecision'
import { Loaded } from '../components/Loaded'
import { AsyncButton, Columns, EmptyState, FormError, Icon, Notice, Page, PersonCard, ProfileBadge, Row, Tag, TextInput, TierBadge } from '../components/ui'
import { can, decidesAccess } from '../domain/access'
import { requesterOf } from '../domain/state'
import { minutesError, requiredError } from '../domain/validate'
import { useAct } from '../hooks/useAct'
import { useSession } from '../hooks/useSession'

/** What waits for a second person: releases, and requests for production access. It is live, and what is decided disappears. */
export const Approvals = () => (
  <Page title="Approvals" subtitle="Releases and access requests waiting for a second person. You can never approve your own.">
    <Columns>
      <Queue title="Releases">
        <Releases />
      </Queue>
      <Queue title="Requests for production access">
        <Requests />
      </Queue>
    </Columns>
  </Page>
)

const Queue = ({ title, children }: { title: string; children: ReactNode }) => (
  <Stack component="section" spacing={1.5} sx={{ minWidth: 0 }}>
    <Typography variant="h2">{title}</Typography>
    {children}
  </Stack>
)

const Cards = ({ label, children }: { label: string; children: ReactNode }) => (
  <Stack component="ul" aria-label={label} spacing={1.5} sx={{ m: 0, p: 0, listStyle: 'none' }}>
    {children}
  </Stack>
)

function Releases() {
  const me = useSession()
  return (
    <Loaded query={useQuery(queries.currentDeployments)}>
      {({ items }) => {
        const waiting = items.filter((it) => it.status === 'pending_approval' && (it.requested_by === me.id || can(me, 'admin', it)))
        if (!waiting.length) return <EmptyState icon="approvals" hint="Releases that need approval appear here, live.">No releases waiting.</EmptyState>
        return (
          <Cards label="Releases waiting">
            {waiting.map((it) => (
              <PersonCard
                key={it.id}
                name={it.requested_by_name ?? it.requested_by}
                title={<Link href={`/deployments/${it.id}`}>{`${it.stack} to ${it.namespace}`}</Link>}
                subtitle={`Asked by ${requesterOf(it)}`}
                badges={<TierBadge tier={it.environment_tier} />}
              >
                <Row>
                  <ProfileBadge profile={it.safety_profile} />
                  <Row end>
                    <DeploymentDecision deployment={it} />
                  </Row>
                </Row>
              </PersonCard>
            ))}
          </Cards>
        )
      }}
    </Loaded>
  )
}

function Requests() {
  const me = useSession()
  return (
    <>
      {me.auth_method === 'break_glass' && <Notice>Break-glass sessions cannot approve grants.</Notice>}
      <Loaded query={useQuery(queries.grants)}>
        {({ items }) => {
          const waiting = items.filter((it) => it.status === 'requested' && (it.requester === me.id || decidesAccess(me, it)))
          if (!waiting.length) return <EmptyState icon="approvals" hint="New requests for your environments appear here without a reload.">No requests waiting.</EmptyState>
          return (
            <Cards label="Requests waiting">
              {waiting.map((it) => (
                <RequestCard key={it.id} grant={it} />
              ))}
            </Cards>
          )
        }}
      </Loaded>
    </>
  )
}

function RequestCard({ grant }: { grant: Schemas['AccessGrant'] }) {
  const me = useSession()
  const name = grant.requester_name ?? grant.requester
  const badges = (
    <>
      <TierBadge tier={grant.environment_tier} />
      <Tag label={`${grant.duration_minutes} min`} />
    </>
  )
  return (
    <PersonCard name={name} title={name} subtitle={`${grant.namespace} on ${grant.target}`} badges={badges}>
      <Typography sx={{ overflowWrap: 'anywhere' }}>
        {grant.reason}
        {grant.ticket_ref && ` (${grant.ticket_ref})`}
      </Typography>
      {grant.requester === me.id && <Typography color="textSecondary">Your own request: someone else decides.</Typography>}
      {grant.requester !== me.id && me.auth_method !== 'break_glass' && <RequestDecision grant={grant} name={name} />}
    </PersonCard>
  )
}

/** Approves a request, for a shorter time if that is enough, or denies it with a reason (GRT-020, GRT-025). */
function RequestDecision({ grant, name }: { grant: Schemas['AccessGrant']; name: string }) {
  const act = useAct()
  const [minutes, setMinutes] = useState(String(grant.duration_minutes))
  const [note, setNote] = useState('')
  const [error, setError] = useState<string | null>(null)
  const what = `${name} for ${grant.namespace}`

  const decide = async (wrong: string | null, send: () => Promise<unknown>, done: string) => {
    setError(wrong)
    if (!wrong) await act(send(), { done, refresh: [['grants']] })
  }
  const approve = () =>
    decide(minutesError(Number(minutes), grant.duration_minutes), () => commands.approveGrant(grant.id, Number(minutes), note.trim()), 'Grant approved')
  const deny = () => decide(requiredError(note, 'A note'), () => commands.denyGrant(grant.id, note.trim()), 'Grant denied')

  return (
    <>
      <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5}>
        <TextInput label="Minutes" type="number" hint="Shorter is fine, longer is not." value={minutes} onChange={setMinutes} />
        <TextInput label="Note" hint="Required to deny." value={note} onChange={setNote} />
      </Stack>
      <FormError text={error} />
      <Row>
        <AsyncButton color="success" variant="contained" startIcon={<Icon name="approve" />} aria-label={`Approve ${what}`} onClick={approve}>
          Approve
        </AsyncButton>
        <AsyncButton color="error" startIcon={<Icon name="close" />} aria-label={`Deny ${what}`} onClick={deny}>
          Deny
        </AsyncButton>
      </Row>
    </>
  )
}
