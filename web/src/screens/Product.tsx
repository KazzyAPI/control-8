import Button from '@mui/material/Button'
import Link from '@mui/material/Link'
import Stack from '@mui/material/Stack'
import { useQuery } from '@tanstack/react-query'
import { useParams } from 'react-router'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { AppState } from '../components/AppState'
import { GitProblems } from '../components/GitProblems'
import { Loaded } from '../components/Loaded'
import { DataTable, EmptyState, ExternalLink, Icon, Page, Row, type Column } from '../components/ui'
import { can } from '../domain/access'
import { stateOf, versionOf } from '../domain/state'
import { moment } from '../domain/time'
import { useNewest } from '../hooks/useNewest'
import { useProduct } from '../hooks/useProduct'
import { useSession } from '../hooks/useSession'

type App = Schemas['Asset']

/** One product: its apps, and which version of each runs where (UI-062). */
export function Product() {
  const { product = '' } = useParams()
  return (
    <Loaded page query={useQuery(queries.applications(product))}>
      {({ items }) => <ProductPage slug={product} apps={items} />}
    </Loaded>
  )
}

function ProductPage({ slug, apps }: { slug: string; apps: App[] }) {
  const { builtin, name, environments, stacks, ready } = useProduct(slug)
  const newest = useNewest()
  const adds = !builtin && can(useSession(), 'operator', { product: slug })
  const add = (
    <Button href={`/p/${slug}/new`} variant="contained" startIcon={<Icon name="add" />}>
      Add an app
    </Button>
  )
  const placesOf = (app: App) => stacks.filter((stack) => stack.asset === app.slug)

  const columns: Column<App>[] = [
    { key: 'app', header: 'App', rowHeader: true, cell: (app) => <Link href={`/p/${slug}/a/${app.slug}`}>{app.name}</Link> },
    ...environments.map(
      (environment): Column<App> => ({
        key: environment.name,
        header: environment.effective_tier === 'prod' && environment.name !== 'prod' ? `${environment.name} (prod)` : environment.name,
        cell: (app) => {
          const stack = placesOf(app).find((it) => it.environment === environment.name)
          return stack ? <AppState stack={stack} image={app.image_repo} /> : '—'
        },
      }),
    ),
    ...(environments.length ? [] : [{ key: 'in', header: 'Runs in', cell: (app: App) => <Places stacks={placesOf(app)} image={app.image_repo} /> }]),
  ]

  return (
    <Page title={name} subtitle={!builtin && <LastRead product={slug} />} actions={adds && add}>
      <GitProblems concerns={(app) => app.product === slug} />
      <DataTable
        label={`Apps of ${name}`}
        columns={columns}
        rows={ready ? apps : undefined}
        rowKey={(app) => app.id}
        signature={(app) =>
          placesOf(app)
            .map((stack) => `${versionOf(stack, app.image_repo)} ${stateOf(stack, newest(stack)).label}`)
            .join()
        }
        empty={
          <EmptyState icon="app" hint={adds && 'Two small YAML files are enough.'} action={adds && add}>
            No apps yet
          </EmptyState>
        }
      />
    </Page>
  )
}

/** Where an app outside every product runs. */
const Places = ({ stacks, image }: { stacks: Schemas['Stack'][]; image: string | null }) =>
  stacks.length ? (
    <Stack spacing={0.5}>
      {stacks.map((stack) => (
        <Row key={stack.id}>
          {stack.namespace}
          <AppState stack={stack} image={image} />
        </Row>
      ))}
    </Stack>
  ) : (
    'Nowhere yet'
  )

/** Where the apps come from, and how fresh that is. */
function LastRead({ product }: { product: string }) {
  const repository = useQuery(queries.gitops).data
  if (!repository?.enabled) return null
  const { web_url: web, synced_at: read } = repository
  return (
    <>
      Apps come from {web ? <ExternalLink href={`${web}/apps/${product}`}>your repository</ExternalLink> : 'your repository'}. Last read {moment(read)}.
    </>
  )
}
