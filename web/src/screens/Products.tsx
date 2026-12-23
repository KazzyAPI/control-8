import Button from '@mui/material/Button'
import Card from '@mui/material/Card'
import CardActionArea from '@mui/material/CardActionArea'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { GitProblems } from '../components/GitProblems'
import { Loaded } from '../components/Loaded'
import { CardGrid, DialogButton, EmptyState, Icon, Loading, Page, Row, StateBadge } from '../components/ui'
import { NewProductDialog } from '../dialogs/NewProductDialog'
import { approves } from '../domain/access'
import { productName } from '../domain/names'
import { stateOf, summaryOf } from '../domain/state'
import { useNewest } from '../hooks/useNewest'
import { useSession } from '../hooks/useSession'

/** The front page: the products of the person, each with how it is doing (UI-061). */
export function Products() {
  const products = useQuery(queries.products)
  return (
    <Page
      title="Products"
      actions={
        useSession().global_admin && (
          <DialogButton startIcon={<Icon name="add" />} dialog={(close) => <NewProductDialog onClose={close} />}>
            New product
          </DialogButton>
        )
      }
    >
      <GitProblems concerns={(app) => !!products.data && !products.data.items.some(({ slug }) => slug === app.product)} />
      <Loaded query={products}>{({ items }) => <ProductCards products={items.filter((it) => !it.builtin || it.counts.applications)} />}</Loaded>
    </Page>
  )
}

function ProductCards({ products }: { products: Schemas['Product'][] }) {
  const stacks = useQuery(queries.inventory).data?.items.filter(({ state }) => state !== 'removed')
  const repository = useQuery(queries.gitops).data
  const newest = useNewest()
  if (!products.length) return <NoProducts />
  if (!stacks) return <Loading />
  return (
    <CardGrid label="Products">
      {products.map((product) => {
        const states = stacks.filter((stack) => stack.product === product.slug).map((stack) => stateOf(stack, newest(stack)))
        const broken = repository?.items.filter((app) => app.error && app.product === product.slug).length ?? 0
        return (
          <li key={product.slug}>
            <ProductCard product={product} summary={summaryOf(states, broken)} />
          </li>
        )
      })}
    </CardGrid>
  )
}

function ProductCard({ product, summary }: { product: Schemas['Product']; summary: ReturnType<typeof summaryOf> }) {
  const { applications } = product.counts
  return (
    <Card sx={{ height: 1 }}>
      <CardActionArea href={`/p/${product.slug}`} sx={{ height: 1, p: 2, display: 'flex', flexDirection: 'column', alignItems: 'stretch', gap: 1 }}>
        <Typography variant="h2" component="span" sx={{ overflowWrap: 'anywhere' }}>
          {productName(product)}
        </Typography>
        {product.description && !product.builtin && <Typography component="span">{product.description}</Typography>}
        <Row bottom>
          <Typography component="span" color="textSecondary">
            {applications} {applications === 1 ? 'app' : 'apps'}
          </Typography>
          <Row end>
            <StateBadge tone={summary.tone} label={summary.text} />
          </Row>
        </Row>
      </CardActionArea>
    </Card>
  )
}

/** Why there is nothing to see, and what to do about it. */
function NoProducts() {
  const me = useSession()
  if (me.global_admin) {
    return (
      <EmptyState
        icon="product"
        hint="Connect a cluster and GitHub, and deploy your first app."
        action={
          <Button href="/setup" variant="contained">
            Start setup
          </Button>
        }
      >
        Nothing here yet
      </EmptyState>
    )
  }
  if (approves(me)) {
    return (
      <EmptyState icon="approvals" hint="You approve requests, and are not in a product yourself." action={<Button href="/approvals">Open approvals</Button>}>
        No products to show
      </EmptyState>
    )
  }
  return (
    <EmptyState icon="product" hint="You only see products you are in. Ask an owner or an admin to add you, then sign in again.">
      You are not in a product yet
    </EmptyState>
  )
}
