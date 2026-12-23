import Button from '@mui/material/Button'
import Link from '@mui/material/Link'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useParams } from 'react-router'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { AppState } from '../components/AppState'
import { RELEASE } from '../components/deployments'
import { Loaded } from '../components/Loaded'
import { AsyncButton, ConfirmButton, DataTable, DialogButton, EmptyState, Loading, Modal, Notice, Page, SectionCard, TierBadge, type Column } from '../components/ui'
import { DeployVersionDialog, type DeployPlace } from '../dialogs/DeployVersionDialog'
import { can } from '../domain/access'
import { releaseText, stateOf } from '../domain/state'
import { useAct } from '../hooks/useAct'
import { useHistory } from '../hooks/useHistory'
import { useNewest } from '../hooks/useNewest'
import { useProduct } from '../hooks/useProduct'
import { useSession } from '../hooks/useSession'

type App = Schemas['Asset']

/** One environment of a product, or one namespace outside every product. */
export function Environment() {
  const { product = '', env = '' } = useParams()
  const { builtin, name, environments, ready } = useProduct(product)
  const namespaces = useQuery({ ...queries.namespaces, enabled: builtin })
  if (!ready || (builtin && !namespaces.data)) {
    return (
      <Page title={env}>
        <Loading />
      </Page>
    )
  }
  const environment = environments.find((it) => it.name === env)
  if (environment) {
    const place = { namespace: environment.namespace, tier: environment.effective_tier, environment }
    return <EnvironmentPage product={product} title={`${name}: ${env}`} place={place} />
  }
  const namespace = namespaces.data?.items.find(({ slug }) => slug === env)
  if (namespace) {
    return <EnvironmentPage product={product} title={namespace.display_name || env} place={{ namespace: env, tier: namespace.environment_tier }} />
  }
  return (
    <Page title="Not found">
      <Notice tone="error">This environment does not exist, or you do not have access to it.</Notice>
    </Page>
  )
}

function EnvironmentPage({ product, title, place }: { product: string; title: string; place: DeployPlace }) {
  const { environment, namespace, tier } = place
  const operates = can(useSession(), 'operator', { product, namespace })
  const stacks = useProduct(product).stacks.filter((stack) => stack.namespace === namespace)
  const newest = useNewest()
  const [deploying, setDeploying] = useState<App | null>(null)
  const at = (app: App) => stacks.find((stack) => stack.asset === app.slug)

  const linkTo = (app: App) => {
    if (environment) return `/p/${product}/a/${app.slug}`
    const stack = at(app)
    return stack && `/n/${namespace}/s/${stack.slug}`
  }
  const columns: Column<App>[] = [
    { key: 'name', header: 'App', rowHeader: true, cell: (app) => (linkTo(app) ? <Link href={linkTo(app)}>{app.name}</Link> : app.name) },
    {
      key: 'state',
      header: 'State',
      cell: (app) => {
        const stack = at(app)
        if (!stack) return 'Not here'
        return (
          <>
            <AppState stack={stack} image={app.image_repo} />
            <Typography color="textSecondary">{stateOf(stack, newest(stack)).why}</Typography>
          </>
        )
      },
    },
    {
      key: 'deploy',
      align: 'right',
      cell: (app) =>
        operates &&
        !app.git_path && (
          <Button variant="contained" aria-label={`Deploy ${app.name}`} onClick={() => setDeploying(app)}>
            Deploy
          </Button>
        ),
    },
  ]
  const onChecks = environment?.release_mode === 'automatic'
  return (
    <Page
      title={title}
      badges={<TierBadge tier={tier} />}
      subtitle={tier === 'prod' && (onChecks ? releaseText(true) : 'A release here waits for someone else to approve it.')}
      actions={<DialogButton dialog={(close) => <History title={title} stacks={stacks} onClose={close} />}>Releases</DialogButton>}
    >
      {tier === 'prod' && environment && <ReleaseMode product={product} environment={environment} />}
      <Loaded query={useQuery(queries.applications(product))}>
        {({ items }) => (
          <DataTable label="Apps" columns={columns} rows={items} rowKey={({ id }) => id} empty={<EmptyState icon="app">This product has no apps</EmptyState>} />
        )}
      </Loaded>
      {deploying && <DeployVersionDialog app={deploying} place={place} stack={at(deploying)} onClose={() => setDeploying(null)} />}
    </Page>
  )
}

/** What was released here. The lists are only read once somebody asks. */
function History({ title, stacks, onClose }: { title: string; stacks: Schemas['Stack'][]; onClose: () => void }) {
  const { ready, deployments } = useHistory(stacks)
  return (
    <Modal title={`Releases to ${title}`} icon="deploy" wide onClose={onClose}>
      <DataTable
        label="Releases"
        maxHeight="24rem"
        columns={[RELEASE.when, RELEASE.app, RELEASE.by, RELEASE.result]}
        rows={ready ? deployments : undefined}
        rowKey={({ id }) => id}
        empty={<EmptyState icon="deploy">Nothing was released here yet</EmptyState>}
      />
    </Modal>
  )
}

/** How production releases are let through here. An admin of the product can ask for people again; only a global admin can leave it to the checks (D-158). */
function ReleaseMode({ product, environment }: { product: string; environment: Schemas['Environment'] }) {
  const me = useSession()
  const act = useAct()
  const { name, release_mode: mode } = environment
  const change = (to: Schemas['ReleaseMode'], done: string) =>
    act(commands.updateEnvironment(product, name, { release_mode: to }), { done, refresh: [['environments', product], ['inventory']] })
  const onChecks = mode === 'automatic'
  return (
    <SectionCard
      title={onChecks ? 'Automatic release' : 'Release with approval'}
      icon="shield"
      subtitle={
        onChecks
          ? 'Policy, pinned image, vulnerability scan and automatic rollback decide. Database changes and exceptions still need a second person.'
          : 'Each release needs an access grant and a second person.'
      }
      actions={
        <>
          {onChecks && can(me, 'admin', { product }) && (
            <AsyncButton onClick={() => change('approval', 'Releases need an approver again')}>Require approval</AsyncButton>
          )}
          {!onChecks && me.global_admin && (
            <ConfirmButton
              color="primary"
              confirm={{
                title: `Automatic release for ${name}`,
                description: `Any operator of ${product} will be able to release to ${name} without a grant or an approver when every check passes. A failed or missing scan blocks the release.`,
                submit: 'Turn on',
                tone: 'warning',
                icon: 'shield',
                phrase: product,
                onConfirm: () => change('automatic', 'Automatic release is on'),
              }}
            >
              Turn on automatic release
            </ConfirmButton>
          )}
        </>
      }
    />
  )
}
