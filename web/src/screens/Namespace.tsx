import Link from '@mui/material/Link'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useParams } from 'react-router'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { NamespaceAudit } from '../components/AuditList'
import { Loaded } from '../components/Loaded'
import { StackTable } from '../components/StackTable'
import { DataTable, DialogButton, EmptyState, Facts, Icon, Page, SectionCard, Tabs, Tag, TierBadge, type Column } from '../components/ui'
import { NewAssetDialog } from '../dialogs/NewAssetDialog'
import { NewStackDialog } from '../dialogs/NewStackDialog'
import { can } from '../domain/access'
import { useSession } from '../hooks/useSession'
import { ApproverGroup } from './People'

type Namespace = Schemas['Namespace']

/** One namespace of a cluster with everything in it. */
export function Namespace() {
  const { ns = '' } = useParams()
  return (
    <Loaded page query={useQuery(queries.namespace(ns))}>
      {(namespace) => <NamespacePage namespace={namespace} />}
    </Loaded>
  )
}

function NamespacePage({ namespace }: { namespace: Namespace }) {
  const me = useSession()
  const [tab, setTab] = useState<'overview' | 'audit' | 'settings'>('overview')
  const { slug, display_name: name, description, environment_tier: tier, approver_group: group } = namespace
  return (
    <Page
      title={name || slug}
      subtitle={description ?? `Namespace ${slug}`}
      badges={
        <>
          <TierBadge tier={tier} />
          <Tag icon={<Icon name="person" />} label={`Approver group: ${group ?? 'none'}`} />
        </>
      }
      actions={
        can(me, 'operator', { namespace: slug }) && (
          <>
            <DialogButton startIcon={<Icon name="app" />} dialog={(close) => <NewAssetDialog namespace={slug} onClose={close} />}>
              New asset
            </DialogButton>
            <DialogButton variant="contained" startIcon={<Icon name="add" />} dialog={(close) => <NewStackDialog namespace={slug} onClose={close} />}>
              New stack
            </DialogButton>
          </>
        )
      }
    >
      <Tabs
        label="Namespace sections"
        value={tab}
        onChange={setTab}
        tabs={[
          { key: 'overview', text: 'Overview', content: () => <Overview namespace={slug} /> },
          { key: 'audit', text: 'Audit', content: () => <NamespaceAudit namespace={slug} /> },
          { key: 'settings', text: 'Settings', content: () => <Settings namespace={namespace} admin={me.global_admin} /> },
        ]}
      />
    </Page>
  )
}

function Overview({ namespace }: { namespace: string }) {
  const stacks = useQuery(queries.inventory).data?.items.filter((stack) => stack.namespace === namespace)
  const columns: Column<Schemas['Asset']>[] = [
    { key: 'name', header: 'Asset', rowHeader: true, cell: (asset) => <Link href={`/n/${namespace}/assets/${asset.slug}`}>{asset.name}</Link> },
    { key: 'image', header: 'Image', cell: (asset) => <code>{asset.image_repo ?? '—'}</code> },
    { key: 'by', header: 'Managed by', cell: (asset) => <Tag label={asset.managed_by} /> },
    { key: 'stacks', header: 'Stacks', align: 'right', cell: (asset) => stacks?.filter((stack) => stack.asset === asset.slug).length },
  ]
  return (
    <>
      <Loaded query={useQuery(queries.assets(namespace))}>
        {({ items }) => (
          <DataTable
            label="Assets"
            columns={columns}
            rows={items}
            rowKey={({ id }) => id}
            empty={
              <EmptyState icon="app" hint="An asset is an app or service; stacks deploy it to a cluster.">
                No assets
              </EmptyState>
            }
          />
        )}
      </Loaded>
      <StackTable stacks={stacks} />
    </>
  )
}

const listed = (items: string[], none: string) => items.join(', ') || none

function Settings({ namespace, admin }: { namespace: Namespace; admin: boolean }) {
  return (
    <>
      {admin && (
        <SectionCard title="Approver group" icon="approvals" subtitle="Members of this group approve prod access for the namespace.">
          <ApproverGroup namespace={namespace} label="Approver group" />
        </SectionCard>
      )}
      <SectionCard title="Effective policy" icon="shield">
        <Loaded query={useQuery(queries.effectivePolicy(namespace.slug))}>
          {(rules) => (
            <Facts
              facts={{
                'Allowed registries': listed(rules.allowed_registries, 'any'),
                'Allowed safety profiles': listed(rules.allowed_safety_profiles, 'any'),
                'Required labels': listed(rules.required_labels, 'none'),
                'Vulnerabilities that block prod': rules.block_severity === 'any' ? 'any' : `${rules.block_severity} and above`,
                'Privileged containers': rules.allow_privileged ? 'allowed' : 'denied',
              }}
            />
          )}
        </Loaded>
      </SectionCard>
    </>
  )
}
