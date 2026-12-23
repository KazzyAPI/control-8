import Button from '@mui/material/Button'
import Link from '@mui/material/Link'
import Stack from '@mui/material/Stack'
import { useQuery } from '@tanstack/react-query'
import { useParams } from 'react-router'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { AccessNotice } from '../components/AccessNotice'
import { Loaded } from '../components/Loaded'
import { CodeBlock, Columns, DialogButton, DiffView, Icon, Notice, Page, ProfileBadge, Row, SectionCard, Tag, TierBadge } from '../components/ui'
import { DeployRevisionDialog } from '../dialogs/DeployRevisionDialog'
import { can } from '../domain/access'
import { baseOf } from '../domain/diff'
import { originOf } from '../domain/names'
import { automatic } from '../domain/state'
import { moment } from '../domain/time'
import { useProdAccess } from '../hooks/useProdAccess'
import { useSession } from '../hooks/useSession'

/** One revision of a stack: what it applies, what changed in it, and whether policy lets it through. */
export function Revision() {
  const { ns = '', stack: slug = '', n = '' } = useParams()
  const at = { namespace: ns, slug }
  const revision = useQuery(queries.revision(at, Number(n)))
  const stack = useQuery(queries.stack(at))
  return (
    <Loaded page query={revision}>
      {(revision) => (
        <Loaded page query={stack}>
          {(stack) => <RevisionPage stack={stack} revision={revision} />}
        </Loaded>
      )}
    </Loaded>
  )
}

type RevisionProps = { stack: Schemas['Stack']; revision: Schemas['Revision'] }

function RevisionPage({ stack, revision }: RevisionProps) {
  const { number, safety_profile: profile, inventory, hidden_changed: hidden = [] } = revision
  const path = `/n/${stack.namespace}/s/${stack.slug}`
  const operates = can(useSession(), 'operator', stack)
  const to = { ...stack, automatic: automatic(stack, profile) }
  const { allowed } = useProdAccess(to)
  const base = baseOf(revision)
  return (
    <Page
      title={`Revision ${number}`}
      tab={`Revision ${number} — ${stack.slug}`}
      subtitle={
        <>
          of <Link href={path}>{stack.slug}</Link> · created {moment(revision.created_at)} by {revision.created_by}
        </>
      }
      badges={
        <>
          <TierBadge tier={stack.environment_tier} />
          <ProfileBadge profile={profile} />
          <Tag label={originOf(revision)} />
        </>
      }
      actions={
        operates && (
          <>
            {!stack.git && <Button href={`${path}/revisions/new?from=${number}`}>Edit as a new revision</Button>}
            <DialogButton
              variant="contained"
              startIcon={<Icon name="deploy" />}
              disabled={!allowed}
              dialog={(close) => <DeployRevisionDialog stack={stack} revision={revision} onClose={close} />}
            >
              Deploy revision {number}
            </DialogButton>
          </>
        )
      }
    >
      {operates && <AccessNotice to={to} />}
      <Columns>
        <SectionCard title="Manifests" icon="document">
          <CodeBlock label="Manifests" maxHeight="60vh">
            {revision.manifests_input ?? revision.compose_input}
          </CodeBlock>
        </SectionCard>
        <Stack spacing={1.5}>
          <PolicyResult result={revision.policy_result} />
          {base !== null && <Changes stack={stack} number={number} base={base} />}
          {hidden.length > 0 && <Notice title="Hidden values changed">{hidden.join(', ')}</Notice>}
          <SectionCard title="Objects" icon="app">
            <Row>{inventory.length ? inventory.map(({ kind, name }) => <Tag key={`${kind}/${name}`} label={`${kind}/${name}`} />) : 'None'}</Row>
          </SectionCard>
        </Stack>
      </Columns>
    </Page>
  )
}

const PolicyResult = ({ result: { allowed, violations, approval_reasons: reasons } }: { result: Schemas['PolicyResult'] }) => (
  <SectionCard title="Policy result" icon="shield">
    {violations.map(({ rule, service, message }) => (
      <Notice key={`${rule}/${service}/${message}`} tone="error" title={rule}>
        {message}
      </Notice>
    ))}
    {!violations.length && <Notice tone={allowed ? 'success' : 'error'}>{allowed ? 'No violations.' : 'Not allowed.'}</Notice>}
    {reasons.length > 0 && <Notice tone="warning">Needs approval: {reasons.join('; ')}</Notice>}
  </SectionCard>
)

const Changes = ({ stack, number, base }: { stack: queries.StackRef; number: number; base: number }) => (
  <SectionCard title={`Changes since revision ${base}`} icon="rollback">
    <Loaded query={useQuery(queries.revisionDiff(stack, number, base))}>{(diff) => <DiffView label="Changes" diff={diff} />}</Loaded>
  </SectionCard>
)
