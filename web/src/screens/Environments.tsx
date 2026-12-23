import Link from '@mui/material/Link'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useParams } from 'react-router'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { Loaded } from '../components/Loaded'
import { ConfirmDialog, DataTable, DialogButton, EmptyState, Icon, Page, TierBadge, type Column } from '../components/ui'
import { EnvironmentDialog } from '../dialogs/EnvironmentDialog'
import { NewAppDialog } from '../dialogs/NewAppDialog'
import { can, UNASSIGNED } from '../domain/access'
import { useAct } from '../hooks/useAct'
import { useOutsideNamespaces } from '../hooks/useAllEnvironments'
import { useProduct } from '../hooks/useProduct'
import { useSession } from '../hooks/useSession'

type Environment = Schemas['Environment']

/** Where the apps of a product can run. For the built-in product these are the namespaces that belong to no product. */
export function Environments() {
  const { product = '' } = useParams()
  return product === UNASSIGNED ? <Namespaces /> : <ProductEnvironments product={product} />
}

/** Records an app by hand. With a repository, apps come from there. */
function NewAppButton({ product }: { product: string }) {
  if (useQuery(queries.gitops).data?.enabled !== false) return null
  return (
    <DialogButton startIcon={<Icon name="app" />} dialog={(close) => <NewAppDialog product={product} onClose={close} />}>
      New app
    </DialogButton>
  )
}

const OUTSIDE: Column<Schemas['Namespace']>[] = [
  {
    key: 'name',
    header: 'Environment',
    rowHeader: true,
    cell: ({ slug, display_name: name }) => <Link href={`/p/${UNASSIGNED}/e/${slug}`}>{name || slug}</Link>,
  },
  { key: 'tier', header: 'Tier', cell: ({ environment_tier: tier }) => <TierBadge tier={tier} /> },
]

function Namespaces() {
  const me = useSession()
  const operates = me.global_admin || me.namespaces.some(({ role }) => role !== 'viewer')
  return (
    <Page title="Environments of Other apps" subtitle="Namespaces that belong to no product." actions={operates && <NewAppButton product={UNASSIGNED} />}>
      <DataTable
        label="Environments"
        columns={OUTSIDE}
        rows={useOutsideNamespaces().data}
        rowKey={({ slug }) => slug}
        empty={<EmptyState icon="layers">No environments</EmptyState>}
      />
    </Page>
  )
}

/** How a release gets into an environment. */
function wayInto({ effective_tier: tier, release_mode: mode }: Environment) {
  if (tier !== 'prod') return 'On merge'
  return mode === 'automatic' ? 'On merge, when every check passes' : 'Someone else approves it'
}

function ProductEnvironments({ product }: { product: string }) {
  const me = useSession()
  const act = useAct()
  const { name } = useProduct(product)
  const [removing, setRemoving] = useState<Environment | null>(null)
  const operates = can(me, 'operator', { product })
  const columns: Column<Environment>[] = [
    { key: 'name', header: 'Environment', rowHeader: true, cell: (it) => <Link href={`/p/${product}/e/${it.name}`}>{it.name}</Link> },
    { key: 'tier', header: 'Tier', cell: (it) => <TierBadge tier={it.effective_tier} /> },
    { key: 'where', header: 'Runs in', cell: (it) => `${it.namespace} on ${it.target}` },
    { key: 'way', header: 'How a release gets there', hideBelow: 'sm', cell: wayInto },
  ]
  return (
    <Loaded page query={useQuery(queries.environments(product))}>
      {({ items }) => (
        <Page
          title={`Environments of ${name}`}
          actions={
            operates && (
              <>
                <NewAppButton product={product} />
                <DialogButton
                  variant="contained"
                  startIcon={<Icon name="add" />}
                  dialog={(close) => <EnvironmentDialog product={product} onClose={close} />}
                >
                  Add environment
                </DialogButton>
              </>
            )
          }
        >
          <DataTable
            label="Environments"
            columns={columns}
            rows={items}
            rowKey={({ id }) => id}
            rowActions={
              can(me, 'admin', { product })
                ? (it) => ({ label: `Actions for ${it.name}`, items: [{ text: 'Remove environment', icon: 'delete', onClick: () => setRemoving(it) }] })
                : undefined
            }
            empty={
              <EmptyState icon="layers" hint="Add an environment for your apps to run in.">
                Nothing here yet
              </EmptyState>
            }
          />
          {removing && (
            <ConfirmDialog
              title={`Remove ${removing.name}`}
              description={`Only an environment without apps can be removed. The namespace ${removing.namespace} stays in the cluster.`}
              submit="Remove environment"
              onConfirm={() =>
                act(commands.removeEnvironment(product, removing.name), { done: `${removing.name} removed`, refresh: [['environments', product]] })
              }
              onClose={() => setRemoving(null)}
            />
          )}
        </Page>
      )}
    </Loaded>
  )
}
