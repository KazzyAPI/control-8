import Link from '@mui/material/Link'
import type { Schemas } from '../api/client'
import { readyOf, statusOf } from '../domain/state'
import { DataTable, EmptyState, ProfileBadge, Row, StatusBadge, TierBadge, type Column } from './ui'

const COLUMNS: Column<Schemas['Stack']>[] = [
  {
    key: 'stack',
    header: 'Stack',
    rowHeader: true,
    cell: (stack) => (
      <Row>
        <Link href={`/n/${stack.namespace}/s/${stack.slug}`}>{stack.slug}</Link>
        <TierBadge tier={stack.environment_tier} />
      </Row>
    ),
  },
  { key: 'profile', header: 'Safety profile', hideBelow: 'md', cell: (stack) => <ProfileBadge profile={stack.safety_profile} /> },
  { key: 'health', header: 'Health', cell: (stack) => <StatusBadge status={statusOf(stack)} /> },
  { key: 'ready', header: 'Ready', cell: readyOf },
  { key: 'target', header: 'Cluster', hideBelow: 'sm', cell: (stack) => stack.target },
]

/** Stacks and how they are doing. A row flashes when its stack changes (UI-024). */
export const StackTable = ({ stacks }: { stacks?: Schemas['Stack'][] }) => (
  <DataTable
    label="Stacks"
    columns={COLUMNS}
    rows={stacks}
    rowKey={({ id }) => id}
    signature={(stack) => `${statusOf(stack)} ${readyOf(stack)} ${stack.safety_profile}`}
    empty={
      <EmptyState icon="layers" hint="A stack is a set of manifests deployed to one cluster.">
        No stacks
      </EmptyState>
    }
  />
)
