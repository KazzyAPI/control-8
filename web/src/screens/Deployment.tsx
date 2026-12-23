import Link from '@mui/material/Link'
import MuiStack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useParams } from 'react-router'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { AccessNotice } from '../components/AccessNotice'
import { DeploymentDecision, refreshDeployment } from '../components/DeploymentDecision'
import { ResultBadge } from '../components/deployments'
import { Loaded } from '../components/Loaded'
import { ReleaseChecks } from '../components/ReleaseChecks'
import {
  AsyncButton,
  CodeBlock,
  CollapsibleCard,
  Columns,
  DataTable,
  DialogButton,
  DiffView,
  Notice,
  Page,
  ProfileBadge,
  Row,
  SectionCard,
  Stepper,
  Tag,
  TierBadge,
  Timeline,
  type Column,
} from '../components/ui'
import { ReleaseDialog } from '../dialogs/ReleaseDialog'
import { ScaleDialog } from '../dialogs/ScaleDialog'
import { can } from '../domain/access'
import { baseOf, foldDiff, imageChanges } from '../domain/diff'
import { imageRefs } from '../domain/images'
import { replicaCount } from '../domain/manifests'
import { reasonOf, stepsOf, type DeployStep } from '../domain/progress'
import { automatic, requesterOf, type Tone } from '../domain/state'
import { moment } from '../domain/time'
import { useAct } from '../hooks/useAct'
import { useNow } from '../hooks/useNow'
import { useProdAccess } from '../hooks/useProdAccess'
import { useSession } from '../hooks/useSession'

type Deployment = Schemas['Deployment']
type Revision = Schemas['Revision']
type Rollout = Schemas['RolloutStatus']

/** One deployment: how far it is, what it changes, and what let it through. */
export function Deployment() {
  const { id = '' } = useParams()
  return (
    <Loaded page query={useQuery(queries.deployment(id))}>
      {(deployment) => <DeploymentPage deployment={deployment} />}
    </Loaded>
  )
}

const stackOf = ({ namespace, stack }: Deployment): queries.StackRef => ({ namespace, slug: stack })

/** Whether a deployment can still change by itself. */
const isOpen = ({ status }: Deployment) => ['pending_approval', 'queued', 'running'].includes(status)

function DeploymentPage({ deployment }: { deployment: Deployment }) {
  const { stack, action, application, product, environment, namespace, revision: number, checks, rollout, error } = deployment
  const at = stackOf(deployment)
  const revision = useQuery({ ...queries.revision(at, number ?? 0), enabled: number !== null }).data
  const base = revision ? baseOf(revision) : null
  const diff = useQuery({ ...queries.revisionDiff(at, number ?? 0, base ?? 0), enabled: base !== null }).data
  const place = environment ?? namespace
  const changed = !!diff && foldDiff(diff).length > 0
  const config = () => {
    if (!revision) return 'Reading the revision.'
    if (base === null) return 'First revision. Nothing to compare.'
    return changed ? `Differs from revision ${base}.` : `Same as revision ${base}.`
  }
  return (
    <Page
      title={action === 'teardown' ? `Remove ${stack} from ${place}` : `Release ${stack} to ${place}`}
      badges={
        <>
          <TierBadge tier={deployment.environment_tier} />
          <ProfileBadge profile={deployment.safety_profile} />
          <ResultBadge deployment={deployment} />
          {deployment.grant_id && <Tag label={`grant ${deployment.grant_id}`} />}
        </>
      }
      subtitle={<History deployment={deployment} />}
      actions={<Actions deployment={deployment} />}
    >
      {deployment.scan_exception && (
        <Notice tone="warning" title="Exception for known vulnerabilities">
          {deployment.scan_exception}
        </Notice>
      )}
      {deployment.grant_bypass && <Notice tone="warning">Ran with grant bypassed (break-glass session).</Notice>}
      {error && <Failure error={error} />}
      <Columns>
        <SectionCard title="Progress" icon="deploy" subtitle={<Clock deployment={deployment} />}>
          <Steps steps={stepsOf(deployment, { image: imageRefs(revision?.manifests_input ?? '').at(-1), config: config() })} />
          {rollout && <RolloutState rollout={rollout} />}
        </SectionCard>
        <MuiStack spacing={1.5}>
          {changed && <Changes diff={diff} from={base} to={number} />}
          {checks && checks.length > 0 && (
            <SectionCard
              title="Release checks"
              icon="shield"
              subtitle={`Checked when the release was requested and again before it started.${deployment.release_mode === 'automatic' ? ' These replace the grant and the approver.' : ''}`}
            >
              <ReleaseChecks checks={checks} />
            </SectionCard>
          )}
          {revision && action !== 'teardown' && !isOpen(deployment) && <RunAgain deployment={deployment} revision={revision} />}
          <Output deployment={deployment} />
          <Link href={`/p/${product}/a/${application}`}>Back to {application}</Link>
        </MuiStack>
      </Columns>
    </Page>
  )
}

/** Who asked for it, who approved it, when, and why. */
function History({ deployment }: { deployment: Deployment }) {
  const { approved_by: approver, approved_by_name: name, started_at: started, finished_at: finished, reason } = deployment
  return (
    <>
      By {requesterOf(deployment)}
      {approver && `, approved by ${name ?? approver}`}
      {finished ? `, ${moment(finished)}` : started && `, started ${moment(started)}`}
      {reason && `: ${reason}`}
    </>
  )
}

/** How long it runs, or took. */
function Clock({ deployment: { started_at: started, finished_at: finished } }: { deployment: Deployment }) {
  const now = useNow()
  if (!started) return 'Not started'
  const seconds = Math.max(0, Math.floor(((finished ? Date.parse(finished) : now) - Date.parse(started)) / 1000))
  return finished ? `Took ${seconds} s` : `${seconds} s`
}

/** Approves, rejects or cancels, while nothing has started. */
function Actions({ deployment }: { deployment: Deployment }) {
  const me = useSession()
  const act = useAct()
  const { id, status, requested_by: requester } = deployment
  if (status !== 'pending_approval' && status !== 'queued') return null
  return (
    <>
      {status === 'pending_approval' && <DeploymentDecision deployment={deployment} />}
      {(requester === me.id || can(me, 'admin', deployment)) && (
        <AsyncButton onClick={() => act(commands.cancelDeployment(id), { done: 'Deployment cancelled', refresh: refreshDeployment(id) })}>
          Cancel deployment
        </AsyncButton>
      )}
    </>
  )
}

function Failure({ error }: { error: string }) {
  const { code, text } = reasonOf(error)
  return (
    <Notice tone="error" role="alert" title="Deployment failed">
      {text} {code && <code>{code}</code>}
    </Notice>
  )
}

const TONES: Record<DeployStep['state'], Tone | undefined> = { done: 'success', current: 'info', failed: 'error', todo: undefined }

const Steps = ({ steps }: { steps: DeployStep[] }) => (
  <Timeline
    label="Deploy steps"
    items={steps.map(({ label, detail, state }) => ({
      id: label,
      tone: TONES[state],
      busy: state === 'current',
      content: (
        <Typography sx={{ overflowWrap: 'anywhere' }}>
          <strong>{label}</strong> {detail}
        </Typography>
      ),
    }))}
  />
)

type Workload = Rollout['workloads'][number]

const WORKLOADS: Column<Workload>[] = [
  { key: 'name', header: 'Workload', rowHeader: true, cell: ({ kind, name }) => `${kind}/${name}` },
  { key: 'ready', header: 'Ready', cell: ({ ready, desired }) => `${ready}/${desired}` },
  { key: 'updated', header: 'Updated', hideBelow: 'sm', cell: ({ updated, desired }) => `${updated}/${desired}` },
  { key: 'reason', header: 'Reason', cell: ({ reason }) => reason },
]

/** The workloads of a rollout, and the way back when it failed. */
const RolloutState = ({ rollout: { state, result, rolled_back_to: to, workloads } }: { rollout: Rollout }) => (
  <>
    {(state === 'rolling_back' || result === 'rolled_back' || result === 'rollback_failed') && (
      <>
        <Notice tone="warning" title={state === 'rolling_back' ? 'Rolling back' : 'Rolled back'}>
          {state === 'rolling_back' ? 'Going back to' : 'The rollout went back to'} revision {to ?? '?'}.
        </Notice>
        <Stepper
          label="Rollback state"
          steps={[
            { label: 'Rollout failed', done: true, failed: true },
            { label: 'Rolling back', done: state !== 'rolling_back' },
            { label: result === 'rollback_failed' ? 'Rollback failed' : 'Restored', done: result === 'rolled_back', failed: result === 'rollback_failed' },
          ]}
        />
      </>
    )}
    {workloads.length > 0 && (
      <DataTable
        label="Rollout"
        columns={WORKLOADS}
        rows={workloads}
        rowKey={({ kind, name }) => `${kind}/${name}`}
        signature={({ ready, updated, available }) => `${ready}/${updated}/${available}`}
      />
    )}
  </>
)

const Changes = ({ diff, from, to }: { diff: string; from: number | null; to: number | null }) => (
  <SectionCard title="What changes" icon="rollback" subtitle={`Revision ${from} to ${to}`}>
    {imageChanges(diff).map((image) => (
      <Row key={image.from}>
        <code>{image.from}</code> → <strong>{image.to}</strong>
      </Row>
    ))}
    <DiffView label="Changes" diff={diff} />
  </SectionCard>
)

/** Deploys the same revision once more, or the same one with another number of copies. */
function RunAgain({ deployment, revision }: { deployment: Deployment; revision: Revision }) {
  const operates = can(useSession(), 'operator', deployment)
  const stack = useQuery({ ...queries.stack(stackOf(deployment)), enabled: operates }).data
  return stack ? <RunAgainCard stack={stack} revision={revision} /> : null
}

function RunAgainCard({ stack, revision }: { stack: Schemas['Stack']; revision: Revision }) {
  const to = { ...stack, automatic: automatic(stack, revision.safety_profile) }
  const { allowed } = useProdAccess(to)
  const copies = stack.git ? null : replicaCount(revision.manifests_input ?? '')
  return (
    <SectionCard title="Run it again" icon="deploy">
      <AccessNotice to={to} />
      {allowed && (
        <Row>
          <DialogButton
            dialog={(close) => <ReleaseDialog stack={stack} revision={revision} name={stack.environment ?? stack.namespace} onClose={close} />}
          >
            Redeploy
          </DialogButton>
          {copies !== null && (
            <DialogButton dialog={(close) => <ScaleDialog stack={stack} revision={revision} copies={copies} onClose={close} />}>Scale</DialogButton>
          )}
        </Row>
      )}
    </SectionCard>
  )
}

/** What the cluster answered. A failure shows it at once. */
function Output({ deployment: { id, status } }: { deployment: Deployment }) {
  const output = useQuery(queries.deploymentOutput(id, status)).data
  if (!output) return null
  return (
    <CollapsibleCard title="Output" icon="document" open={status === 'failed'}>
      <CodeBlock label="Deployment output">{output}</CodeBlock>
    </CollapsibleCard>
  )
}
