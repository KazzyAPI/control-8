import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { AdminPage } from '../components/AdminPage'
import { Loaded } from '../components/Loaded'
import { CardGrid, EmptyState, Facts, Notice, SectionCard, StatusBadge, TierBadge } from '../components/ui'
import { moment } from '../domain/time'

/** Where Control 8 can deploy, and whether it gets through. */
export const Clusters = () => (
  <AdminPage title="Clusters" subtitle="Where Control 8 can deploy. They are configured at install (C8_TARGETS), never here.">
    {() => <ClusterCards />}
  </AdminPage>
)

const ClusterCards = () => (
  <Loaded query={useQuery(queries.targets)}>
    {({ items }) =>
      items.length ? (
        <CardGrid min="24rem" label="Clusters">
          {items.map((target) => (
            <li key={target.name}>
              <ClusterCard target={target} />
            </li>
          ))}
        </CardGrid>
      ) : (
        <EmptyState icon="cluster" hint="Set C8_TARGETS in the Control 8 deployment.">
          No clusters configured.
        </EmptyState>
      )
    }
  </Loaded>
)

const ClusterCard = ({ target }: { target: Schemas['Target'] }) => (
  <SectionCard
    title={target.name}
    icon="cluster"
    actions={
      <>
        <TierBadge tier={target.environment_tier} />
        <StatusBadge status={target.reachable ? 'reachable' : 'unreachable'} />
      </>
    }
  >
    <Facts facts={{ Kind: target.kind, Sync: target.sync, Version: target.server_version, 'Last seen': moment(target.last_seen_at) }} />
    {target.last_error && (
      <Notice tone="error" title="Last error">
        <Typography component="code">{target.last_error}</Typography>
      </Notice>
    )}
  </SectionCard>
)
