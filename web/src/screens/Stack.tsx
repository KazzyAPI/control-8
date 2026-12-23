import Button from '@mui/material/Button'
import Card from '@mui/material/Card'
import Link from '@mui/material/Link'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useNavigate, useParams } from 'react-router'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { AccessNotice } from '../components/AccessNotice'
import { NamespaceAudit } from '../components/AuditList'
import { RELEASE } from '../components/deployments'
import { GitNotice } from '../components/GitNotice'
import { Loaded } from '../components/Loaded'
import { TargetNotice } from '../components/TargetNotice'
import {
  ConfirmButton,
  DataTable,
  DialogButton,
  EmptyState,
  Facts,
  Icon,
  Notice,
  Page,
  ProfileBadge,
  Row,
  SectionCard,
  StatusBadge,
  Tabs,
  Tag,
  TierBadge,
  Tip,
  usePages,
  type Column,
} from '../components/ui'
import { ImageUpdateDialog, type ContainerRef } from '../dialogs/ImageUpdateDialog'
import { can } from '../domain/access'
import { shortDigest, unpinned } from '../domain/images'
import { originOf, stackTab } from '../domain/names'
import { readyOf, releasesOnChecks, statusOf } from '../domain/state'
import { moment } from '../domain/time'
import { useAct } from '../hooks/useAct'
import { useProdAccess } from '../hooks/useProdAccess'
import { useSession } from '../hooks/useSession'

type Stack = Schemas['Stack']

/** One stack: what runs in the cluster, its revisions and what was deployed. */
export function Stack() {
  const { ns = '', stack = '' } = useParams()
  return (
    <Loaded page query={useQuery(queries.stack({ namespace: ns, slug: stack }))}>
      {(found) => <StackPage stack={found} />}
    </Loaded>
  )
}

const pathOf = ({ namespace, slug }: queries.StackRef) => `/n/${namespace}/s/${slug}`

function StackPage({ stack }: { stack: Stack }) {
  const me = useSession()
  const [tab, setTab] = useState<'overview' | 'revisions' | 'audit' | 'settings'>('overview')
  const { namespace, slug, product, asset, target, git, desired_revision: revision } = stack
  const operates = can(me, 'operator', stack)
  const edits = operates && !git
  return (
    <Page
      title={slug}
      tab={stackTab(stack)}
      subtitle={
        <>
          <Link href={`/p/${product}/a/${asset}`}>{asset}</Link> · {can(me, 'viewer', { namespace }) ? <Link href={`/n/${namespace}`}>{namespace}</Link> : namespace} on{' '}
          {target}
        </>
      }
      badges={
        <>
          <TierBadge tier={stack.environment_tier} />
          <ProfileBadge profile={stack.safety_profile} />
        </>
      }
      actions={
        edits && (
          <Button variant="contained" startIcon={<Icon name="add" />} href={`${pathOf(stack)}/revisions/new${revision ? `?from=${revision}` : ''}`}>
            New revision
          </Button>
        )
      }
    >
      {git && <GitNotice git={git} />}
      <TargetNotice target={target} />
      {stack.rollout_frozen && (
        <Notice tone="error" role="alert" title="Automatic updates stopped after a failed rollback">
          An admin must deploy a revision to continue.
        </Notice>
      )}
      {operates && <AccessNotice to={{ ...stack, automatic: releasesOnChecks(stack) }} />}
      <Summary stack={stack} />
      <Tabs
        label="Stack sections"
        value={tab}
        onChange={setTab}
        tabs={[
          { key: 'overview', text: 'Overview', content: () => <Overview stack={stack} /> },
          { key: 'revisions', text: 'Revisions', content: () => <Revisions stack={stack} /> },
          { key: 'audit', text: 'Audit', content: () => <NamespaceAudit namespace={namespace} /> },
          ...(edits ? [{ key: 'settings' as const, text: 'Settings', content: () => <Settings stack={stack} /> }] : []),
        ]}
      />
    </Page>
  )
}

/** What runs, in one line. The digest of the image is with its workload below. */
function Summary({ stack }: { stack: Stack }) {
  const image = stack.services.find((service) => service.image_ref)?.image_ref
  return (
    <Card component="section" aria-label="Summary" sx={{ px: 2, py: 1.5 }}>
      <Facts
        facts={{
          'Running image': <code>{image ? unpinned(image) : 'No image yet'}</code>,
          Health: <StatusBadge status={statusOf(stack)} />,
          'Copies ready': readyOf(stack),
          Cluster: stack.target,
          Revision: stack.desired_revision && (
            <Link href={`${pathOf(stack)}/revisions/${stack.desired_revision}`}>Revision {stack.desired_revision}</Link>
          ),
        }}
      />
    </Card>
  )
}

type Service = Stack['services'][number]

const readyIn = ({ ready_replicas: ready, desired_replicas: desired }: Service) => `${ready}/${desired}`

const WORKLOADS: Column<Service>[] = [
  {
    key: 'name',
    header: 'Workload',
    rowHeader: true,
    cell: ({ name, is_database: database }) => (
      <Row>
        {name}
        {database && <Tag label="database" />}
      </Row>
    ),
  },
  { key: 'health', header: 'Status', cell: ({ health }) => <StatusBadge status={health} /> },
  { key: 'ready', header: 'Ready', cell: readyIn },
  { key: 'image', header: 'Image', hideBelow: 'md', cell: ({ image_ref: ref }) => <code>{ref ? unpinned(ref) : '—'}</code> },
  {
    key: 'digest',
    header: 'Digest',
    hideBelow: 'lg',
    cell: ({ image_id: id }) => (
      <Tip tip={id ?? undefined}>
        <code>{id ? shortDigest(id) : '—'}</code>
      </Tip>
    ),
  },
]

const DEPLOYMENTS = [RELEASE.when, RELEASE.revision, RELEASE.profile, RELEASE.by, RELEASE.result]

function Overview({ stack }: { stack: Stack }) {
  const deployments = useQuery(queries.deployments(stack))
  const { shown, pager } = usePages(deployments.data?.items ?? [], 5)
  return (
    <>
      <DataTable
        label="Workloads"
        columns={WORKLOADS}
        rows={stack.services}
        rowKey={({ name }) => name}
        signature={(service) => `${readyIn(service)} ${service.health} ${service.image_ref}`}
        empty={
          <EmptyState icon="app" hint="They appear once the first revision is deployed.">
            No workloads
          </EmptyState>
        }
      />
      <ClusterState stack={stack} />
      <DataTable
        label="Deployments"
        columns={DEPLOYMENTS}
        rows={deployments.data && shown}
        rowKey={({ id }) => id}
        signature={({ status }) => status}
        empty={<EmptyState icon="deploy">No deployments yet</EmptyState>}
      />
      {pager}
    </>
  )
}

const DRIFT: Record<Stack['drift'][number]['kind'], string> = {
  service_missing: 'A workload is missing',
  service_extra: 'An unknown workload runs',
  image_mismatch: 'Another image runs',
  label_mismatch: 'Labels were changed',
  parachute_drift: 'Parachute reports a difference',
}

/** Where the cluster differs from the revision, and which newer images there are. */
const ClusterState = ({ stack: { state, health, drift, digest_status: images } }: { stack: Stack }) => (
  <>
    {drift.map(({ kind, service, message }) => (
      <Notice key={`${kind}/${service}`} tone="warning" title={DRIFT[kind]}>
        {message}
      </Notice>
    ))}
    {images?.updates.map(({ workload, container, current, available }) => (
      <Notice key={`${workload}/${container}`} title="A newer image is available">
        {workload}/{container}: {current ?? 'unknown'} → {available}
      </Notice>
    ))}
    {images?.error && <Notice tone="warning">Could not look for newer images: {images.error}</Notice>}
    <Typography color="textSecondary">
      {state === 'active' && health !== 'unknown' && !drift.length && 'The cluster matches the desired revision. '}
      {!images?.updates.length && !images?.error && `No newer images${images ? ` (checked ${moment(images.checked_at)})` : ''}.`}
    </Typography>
  </>
)

function Revisions({ stack }: { stack: Stack }) {
  const { data } = useQuery(queries.revisions(stack))
  const { shown, pager } = usePages(data?.items ?? [], 10)
  const columns: Column<Schemas['Revision']>[] = [
    { key: 'number', header: 'Revision', rowHeader: true, cell: ({ number }) => <Link href={`${pathOf(stack)}/revisions/${number}`}>Revision {number}</Link> },
    { key: 'profile', header: 'Safety profile', cell: (it) => <ProfileBadge profile={it.safety_profile} /> },
    { key: 'origin', header: 'From', cell: originOf },
    { key: 'created', header: 'Created', hideBelow: 'sm', cell: (it) => moment(it.created_at) },
  ]
  return (
    <>
      <DataTable
        label="Revisions"
        columns={columns}
        rows={data && shown}
        rowKey={({ id }) => id}
        empty={
          <EmptyState icon="document" hint="A revision is a saved, policy-checked set of manifests.">
            No revisions yet
          </EmptyState>
        }
      />
      {pager}
    </>
  )
}

/** Changes the version of a container, or removes the stack. Buttons for production follow the access of the person (UI-016). */
function Settings({ stack }: { stack: Stack }) {
  const updates = stack.state === 'active' && stack.safety_profile === 'managed_rollout'
  return (
    <>
      {updates && <Containers stack={stack} />}
      <Removal stack={stack} />
    </>
  )
}

function Containers({ stack }: { stack: Stack }) {
  const { allowed } = useProdAccess({ ...stack, automatic: releasesOnChecks(stack) })
  const containers = stack.services.flatMap(({ name: workload, containers }) =>
    containers.map(({ name: container, image }): ContainerRef => ({ workload, container, image })),
  )
  const columns: Column<ContainerRef>[] = [
    { key: 'name', header: 'Container', rowHeader: true, cell: ({ workload, container }) => `${workload} / ${container}` },
    { key: 'image', header: 'Image', cell: ({ image }) => <code>{image}</code> },
    {
      key: 'update',
      align: 'right',
      cell: (it) => (
        <DialogButton
          disabled={!allowed}
          aria-label={`Update image of ${it.workload} ${it.container}`}
          dialog={(close) => <ImageUpdateDialog stack={stack} {...it} onClose={close} />}
        >
          Update image
        </DialogButton>
      ),
    },
  ]
  return (
    <SectionCard flush title="Container images" icon="app" subtitle="Change the version. The image name stays.">
      <DataTable label="Container images" columns={columns} rows={containers} rowKey={({ workload, container }) => `${workload}/${container}`} />
    </SectionCard>
  )
}

function Removal({ stack }: { stack: Stack }) {
  const act = useAct()
  const navigate = useNavigate()
  const { allowed } = useProdAccess({ ...stack, automatic: false })
  const { namespace, slug, product, asset, environment_tier: tier } = stack
  const draft = stack.state === 'draft'
  const remove = (reason: string) =>
    act(commands.removeStack(stack, reason, tier), {
      done: draft ? 'Draft deleted' : 'Removal requested',
      refresh: [['inventory'], ['deployments', namespace, slug]],
      next: (deployment) => navigate(deployment ? `/deployments/${deployment.id}` : `/p/${product}/a/${asset}`),
    })
  return (
    <SectionCard
      title={draft ? 'Delete this draft' : 'Remove from the cluster'}
      icon="delete"
      subtitle={draft ? 'It was never deployed.' : 'Its workloads stop. Stored data is never deleted.'}
      actions={
        <ConfirmButton
          disabled={!draft && !allowed}
          confirm={{
            title: draft ? 'Delete draft stack' : `Tear down ${slug}`,
            description: draft
              ? 'The draft and its revisions are removed.'
              : 'Workloads are removed from the cluster. Persistent volumes are never deleted.',
            submit: draft ? 'Delete draft' : 'Tear down',
            askReason: true,
            phrase: tier === 'prod' && !draft ? namespace : undefined,
            onConfirm: remove,
          }}
        >
          {draft ? 'Delete draft' : 'Teardown'}
        </ConfirmButton>
      }
    />
  )
}
