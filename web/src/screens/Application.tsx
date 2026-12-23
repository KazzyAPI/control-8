import Button from '@mui/material/Button'
import Typography from '@mui/material/Typography'
import { useQueries, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useParams } from 'react-router'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { RELEASE } from '../components/deployments'
import { Loaded } from '../components/Loaded'
import { PlaceCard } from '../components/PlaceCard'
import { CardGrid, DataTable, DialogButton, EmptyState, ExternalButton, Icon, Loading, Notice, Page, SectionCard, TierBadge } from '../components/ui'
import { DeployVersionDialog } from '../dialogs/DeployVersionDialog'
import { EnvironmentDialog } from '../dialogs/EnvironmentDialog'
import { PipelineDialog } from '../dialogs/PipelineDialog'
import { can } from '../domain/access'
import { useHistory } from '../hooks/useHistory'
import { useNewest } from '../hooks/useNewest'
import { useProduct } from '../hooks/useProduct'
import { useSession } from '../hooks/useSession'

type App = Schemas['Asset']
type Environment = Schemas['Environment']
type Stack = Schemas['Stack']

/** One app: where it runs, why something is not live, and what gets it there (UI-063). */
export function Application() {
  const { product = '', app = '' } = useParams()
  const query = useQuery(queries.applications(product))
  return (
    <Loaded page query={query}>
      {({ items }) => {
        const found = items.find(({ slug }) => slug === app)
        if (found) return <ApplicationPage product={product} app={found} />
        return (
          <Page title="Not found">
            <Notice tone="error">This app does not exist, or you do not have access to it.</Notice>
          </Page>
        )
      }}
    </Loaded>
  )
}

/** A place on the page: where the app runs, or an environment it is not in yet. */
type Spot = { environment?: Environment; stack?: Stack }

/** The environments of the product in their order, then what runs outside of them. Git decides where its own apps run. */
function spotsOf(app: App, environments: Environment[], stacks: Stack[]): Spot[] {
  const named = environments.map((environment) => ({ environment, stack: stacks.find((stack) => stack.environment === environment.name) }))
  const others = stacks.filter((stack) => !environments.some(({ name }) => name === stack.environment)).map((stack) => ({ stack }))
  return [...named, ...others].filter(({ stack }) => stack || !app.git_path)
}

function ApplicationPage({ product, app }: { product: string; app: App }) {
  const { builtin, environments, stacks: all, ready } = useProduct(product)
  const repository = useQuery(queries.gitops).data
  const newest = useNewest()
  const operates = can(useSession(), 'operator', { product, namespace: app.namespace })
  const [deploying, setDeploying] = useState<Environment | null>(null)
  const stacks = all.filter((stack) => stack.asset === app.slug)
  const runsIn = (environment: Environment) => stacks.find((stack) => stack.environment === environment.name)
  const problem = repository?.items.find((it) => it.product === product && it.application === app.slug)?.error
  const spots = spotsOf(app, environments, stacks)

  return (
    <Page
      title={app.name}
      subtitle={app.image_repo && <code>{app.image_repo}</code>}
      actions={
        <>
          {operates && !builtin && (
            <DialogButton
              startIcon={<Icon name="add" />}
              dialog={(close) => <EnvironmentDialog app={app} product={product} unused={environments.filter((it) => !runsIn(it))} onClose={close} />}
            >
              Add environment
            </DialogButton>
          )}
          {operates && app.git_path && stacks.length > 0 && (
            <DialogButton
              dialog={(close) => (
                <PipelineDialog app={app} environments={environments.filter(runsIn)} versioned={stacks.some(({ git }) => git?.version != null)} onClose={close} />
              )}
            >
              GitHub Actions
            </DialogButton>
          )}
          {app.git_path && repository?.web_url && <ExternalButton href={`${repository.web_url}/${app.git_path}`}>Edit the YAML</ExternalButton>}
        </>
      }
    >
      {problem && (
        <Notice tone="error" role="alert" title="The YAML has a problem">
          {problem}. What runs now stays as it is.
        </Notice>
      )}
      {!ready && <Loading />}
      {ready && !spots.length && <EmptyState icon="app">This app does not run anywhere yet</EmptyState>}
      {spots.length > 0 && (
        <CardGrid label="Environments">
          {spots.map(({ environment, stack }) => {
            const deploy = operates && !app.git_path && environment ? () => setDeploying(environment) : undefined
            return (
              <li key={stack?.id ?? environment?.id}>
                {stack ? (
                  <PlaceCard app={app} stack={stack} name={environment?.name ?? stack.namespace} last={newest(stack)} onDeploy={deploy} />
                ) : (
                  environment && <EmptyPlace environment={environment} onDeploy={deploy} />
                )}
              </li>
            )
          })}
        </CardGrid>
      )}
      <Releases stacks={stacks} />
      {deploying && (
        <DeployVersionDialog
          app={app}
          place={{ namespace: deploying.namespace, tier: deploying.effective_tier, environment: deploying }}
          stack={runsIn(deploying)}
          onClose={() => setDeploying(null)}
        />
      )}
    </Page>
  )
}

/** An environment that the app is not in yet. */
const EmptyPlace = ({ environment, onDeploy }: { environment: Environment; onDeploy?: () => void }) => (
  <SectionCard
    title={
      <>
        <Typography variant="h2">{environment.name}</Typography>
        {environment.effective_tier === 'prod' && <TierBadge tier="prod" />}
      </>
    }
  >
    <Typography color="textSecondary">Not running here.</Typography>
    {onDeploy && (
      <Button onClick={onDeploy} sx={{ alignSelf: 'flex-start' }}>
        Deploy here
      </Button>
    )}
  </SectionCard>
)

const SHOWN = 10

/** The newest releases of an app. One from Git is known by its commit. */
function Releases({ stacks }: { stacks: Stack[] }) {
  const { deployments } = useHistory(stacks)
  const lists = useQueries({ queries: stacks.map(queries.revisions) })
  const commits = new Map(
    stacks.flatMap(({ namespace }, index) => (lists[index].data?.items ?? []).map(({ number, git_commit: commit }) => [`${namespace}/${number}`, commit])),
  )
  const changeOf = ({ action, namespace, revision }: Schemas['Deployment']) => {
    if (action === 'teardown') return 'Removed'
    const commit = commits.get(`${namespace}/${revision}`)
    return commit ? <code>{commit.slice(0, 7)}</code> : `Revision ${revision ?? '—'}`
  }
  if (!deployments.length) return null
  return (
    <SectionCard flush title="Releases" icon="deploy">
      <DataTable
        label="Releases"
        columns={[RELEASE.when, RELEASE.where, { key: 'what', header: 'Change', hideBelow: 'sm', cell: changeOf }, RELEASE.by, RELEASE.result]}
        rows={deployments.slice(0, SHOWN)}
        rowKey={({ id }) => id}
        signature={({ status }) => status}
      />
    </SectionCard>
  )
}
