import Button from '@mui/material/Button'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { Loaded } from '../components/Loaded'
import { RevokeButton } from '../components/RevokeButton'
import { CardGrid, EmptyState, Icon, Page, PersonCard, Row, StatusBadge, TimeLeft, Timeline, type TimelineItem } from '../components/ui'
import { moment, remaining } from '../domain/time'
import { useNow } from '../hooks/useNow'
import { useSession } from '../hooks/useSession'

type Grant = Schemas['AccessGrant']

/** The person's own requests for production access, and how each one went. */
export function MyGrants() {
  const me = useSession()
  return (
    <Page
      title="My production access"
      subtitle="Your requests for time-boxed prod access, and how each one went."
      actions={
        <Button href="/access/request" variant="contained" startIcon={<Icon name="add" />}>
          Request access
        </Button>
      }
    >
      <GrantCards keep={(grant) => grant.requester === me.id} empty="You have not asked for access yet." />
    </Page>
  )
}

/** Everybody's production access that is in effect. */
export const ActiveGrants = () => (
  <Page title="All production access" subtitle="Prod access that is in effect right now.">
    <GrantCards keep={(_, live) => live} empty="Nobody has production access right now." />
  </Page>
)

/** Grants as cards. Whether one is live is judged every second, so a card moves on without a reload (UI-016). */
function GrantCards({ keep, empty }: { keep: (grant: Grant, live: boolean) => boolean; empty: string }) {
  const now = useNow()
  return (
    <Loaded query={useQuery(queries.grants)}>
      {({ items }) => {
        const all = items.map((grant) => ({ grant, live: grant.status === 'active' && !!remaining(grant.expires_at, now) }))
        const shown = all.filter(({ grant, live }) => keep(grant, live))
        if (!shown.length) return <EmptyState icon="key" hint="Prod changes need an approved, time-boxed grant.">{empty}</EmptyState>
        return (
          <CardGrid label="Grants" min="26rem">
            {shown.map(({ grant, live }) => (
              <GrantCard key={grant.id} grant={grant} live={live} />
            ))}
          </CardGrid>
        )
      }}
    </Loaded>
  )
}

function GrantCard({ grant, live }: { grant: Grant; live: boolean }) {
  const name = grant.requester_name ?? grant.requester
  return (
    <PersonCard
      name={name}
      title={`${grant.namespace} on ${grant.target}`}
      subtitle={name}
      badges={<StatusBadge status={grant.status === 'active' && !live ? 'expired' : grant.status} />}
    >
      <Typography sx={{ overflowWrap: 'anywhere' }}>{grant.reason}</Typography>
      {live && grant.expires_at && <TimeLeft label={`Time left for ${grant.namespace}`} until={grant.expires_at} minutes={grant.duration_minutes} />}
      <Timeline label={`What happened to the access for ${grant.namespace}`} items={lifeOf(grant)} />
      <Row end>
        <RevokeButton grant={grant} />
      </Row>
    </PersonCard>
  )
}

/** Who did what to a grant, and when. */
function lifeOf(grant: Grant): TimelineItem[] {
  const denied = grant.status === 'denied'
  const because = (reason: string | null) => (reason ? `: ${reason}` : '')
  const steps: [at: string | null, tone: TimelineItem['tone'], text: string][] = [
    [grant.created_at, 'primary', `Requested by ${grant.requester_name ?? grant.requester}`],
    [
      grant.decided_at,
      denied ? 'error' : 'success',
      `${denied ? 'Denied' : 'Approved'} by ${grant.approver_name ?? grant.approver ?? 'an approver'}${because(grant.decision_note)}`,
    ],
    [grant.starts_at, 'primary', 'Access starts'],
    [grant.expires_at, 'warning', 'Access ends'],
    [grant.revoked_at, 'error', `Revoked by ${grant.revoked_by ?? 'an approver'}${because(grant.revoke_reason)}`],
  ]
  return steps.flatMap(([at, tone, text]) =>
    at
      ? [
          {
            id: text,
            tone,
            content: (
              <>
                {text}{' '}
                <Typography component="span" color="textSecondary">
                  {moment(at)}
                </Typography>
              </>
            ),
          },
        ]
      : [],
  )
}
