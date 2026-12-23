import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Link from '@mui/material/Link'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useState, type ReactNode } from 'react'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { createProductWithPlaces } from '../api/workflows'
import { AdminPage } from '../components/AdminPage'
import { ConnectRepository } from '../components/ConnectRepository'
import { ConnectSignIn } from '../components/ConnectSignIn'
import { Loaded } from '../components/Loaded'
import { StarterFiles } from '../components/StarterFiles'
import { CollapsibleCard, Form, Loading, Notice, PhraseInput, phraseError, Row, SelectInput, StatusBadge, TextInput, TierBadge, Toggle } from '../components/ui'
import { lastSignIn } from '../domain/signIn'
import { requiredError, slugError, slugOf } from '../domain/validate'
import { useAct } from '../hooks/useAct'

/** No event says that a repository was connected, so this page asks for as long as it is open (D-163). */
const ASK_MS = 5000

/** From an empty install to a first app that runs from Git. */
export const Setup = () => (
  <AdminPage title="Setup" subtitle="Six steps to your first app running from Git. Skip any, leave, and come back.">
    {() => <SetupLoader />}
  </AdminPage>
)

const SetupLoader = () => <Loaded query={useQuery(queries.targets)}>{({ items }) => <Steps targets={items} />}</Loaded>

type Step = { title: string; done: boolean; content: ReactNode }

/**
 * Every step reads its state from the server, so the guide can be left and resumed. The step to do next is open, and any other opens on
 * demand. Nothing shows before the state of all of them is known, or the wrong one would open for a moment.
 */
function Steps({ targets }: { targets: Schemas['Target'][] }) {
  const [picked, setPicked] = useState('')
  const [adding, setAdding] = useState(false)
  const [toggled, setToggled] = useState<Record<string, boolean>>({})
  const signIn = useQuery(queries.signIn)
  const signIns = useQuery(queries.signIns)
  const allProducts = useQuery(queries.products)
  const repository = useQuery({ ...queries.gitops, refetchInterval: ASK_MS })
  const products = allProducts.data?.items.filter(({ builtin }) => !builtin) ?? []
  const product = products.find(({ slug }) => slug === picked) ?? products.at(0)
  const places = useQuery({ ...queries.environments(product?.slug ?? ''), enabled: !!product })
  const environments = places.data?.items ?? []
  const git = repository.data
  const apps = git?.items.filter((app) => app.product === product?.slug) ?? []
  const [ready, setReady] = useState(false)
  if (!ready) {
    if ([signIn, signIns, allProducts, repository, places].some(({ isLoading }) => isLoading)) return <Loading />
    setReady(true)
  }

  const steps: Step[] = [
    { title: 'Reach the cluster', done: targets.some(({ reachable }) => reachable), content: <Clusters targets={targets} /> },
    {
      title: 'Let people sign in',
      done: !!signIn.data?.provider && !signIn.data.problem && !!lastSignIn(signIns.data?.items),
      content: <Loaded query={signIn}>{(options) => <ConnectSignIn options={options} />}</Loaded>,
    },
    {
      title: 'Create a product',
      done: environments.length > 0 && !adding,
      content: (
        <>
          {products.length > 0 && (
            <SelectInput
              label="Product"
              value={adding ? '' : (product?.slug ?? '')}
              options={[...products.map(({ slug, name }) => ({ value: slug, text: name })), { value: '', text: 'New product…' }]}
              onChange={(slug) => {
                setAdding(!slug)
                setPicked(slug)
              }}
            />
          )}
          {!adding && environments.length > 0 ? (
            <EnvironmentList product={product?.slug ?? ''} environments={environments} />
          ) : (
            targets[0] && (
              <ProductForm
                key={adding ? '' : product?.slug}
                existing={adding ? undefined : product}
                target={targets[0].name}
                onDone={(slug) => {
                  setPicked(slug)
                  setAdding(false)
                }}
              />
            )
          )}
        </>
      ),
    },
    { title: 'Connect GitHub', done: !!git?.commit, content: <ConnectRepository status={git} /> },
    {
      title: 'Add your first app',
      done: apps.length > 0,
      content:
        product && environments.length > 0 ? (
          <StarterFiles key={product.slug} product={product.slug} environments={environments} />
        ) : (
          <Typography>Create a product with an environment first.</Typography>
        ),
    },
    {
      title: 'Watch it deploy',
      done: apps.some((app) => app.environments.some(({ status }) => status === 'synced')),
      content: <FirstApps apps={apps} />,
    },
  ]
  const undone = steps.flatMap(({ done }, index) => (done ? [] : [index]))
  const current = undone.find((index) => index > steps.findLastIndex(({ done }) => done)) ?? undone[0]
  return (
    <>
      {current === undefined && (
        <Notice tone="success" title="Everything is connected">
          Merging a change in the repository now releases it. <Link href={`/p/${product?.slug}`}>See your apps</Link>
        </Notice>
      )}
      {steps.map(({ title, done, content }, index) => (
        <CollapsibleCard
          key={title}
          title={`${index + 1}. ${title}${done ? ' (done)' : ''}`}
          open={toggled[title] ?? index === current}
          onToggle={(open) => setToggled({ ...toggled, [title]: open })}
        >
          {content}
        </CollapsibleCard>
      ))}
    </>
  )
}

const Clusters = ({ targets }: { targets: Schemas['Target'][] }) =>
  targets.length ? (
    targets.map((target) => (
      <Row key={target.name}>
        <strong>{target.name}</strong>
        <TierBadge tier={target.environment_tier} />
        <StatusBadge status={target.reachable ? 'reachable' : 'unreachable'} />
      </Row>
    ))
  ) : (
    <Notice tone="warning" title="No cluster">
      Set <code>C8_TARGETS</code> in the <code>control8-config</code> ConfigMap. The sample manifest already has the cluster Control 8 runs in.
    </Notice>
  )

const EnvironmentList = ({ product, environments }: { product: string; environments: Schemas['Environment'][] }) =>
  environments.map(({ name, effective_tier: tier, namespace }) => (
    <Row key={name}>
      <Link href={`/p/${product}/e/${name}`}>{name}</Link>
      <TierBadge tier={tier} />
      <span>namespace {namespace}</span>
    </Row>
  ))

type ProductFormProps = { existing?: Schemas['Product']; target: string; onDone: (slug: string) => void }

/** The longest name with which "-prod" still fits a namespace. */
const LONGEST = 27

/** Creates a product with its first environments, or the environments of one that has none (SET-002). */
function ProductForm({ existing, target, onDone }: ProductFormProps) {
  const act = useAct()
  const [name, setName] = useState('')
  const [prod, setProd] = useState(false)
  const [approvers, setApprovers] = useState('')
  const [typed, setTyped] = useState('')
  const slug = existing?.slug ?? slugOf(name)
  const error =
    slugError(slug, 'The name') ??
    (slug.length > LONGEST ? 'Choose a shorter name' : null) ??
    (prod ? (requiredError(approvers, 'Who approves production') ?? phraseError(typed, slug)) : null)
  const create = () =>
    act(createProductWithPlaces({ slug, name, target, approvers, prod }), {
      done: `${slug} is ready`,
      refresh: [['products'], ['namespaces'], ['environments', slug]],
      next: onDone,
    })
  return (
    <Form label="Create a product" submit={existing ? 'Create environments' : 'Create product'} error={error} onSubmit={create}>
      {!existing && (
        <TextInput
          label="Product name"
          hint={slug ? `Recorded as ${slug}. It gets a dev environment in namespace ${slug}-dev.` : 'For example Shop'}
          value={name}
          onChange={setName}
        />
      )}
      <Toggle
        label="Add a production environment"
        hint="Every release there waits for a second person, until you choose automatic checks."
        value={prod}
        onChange={setProd}
      />
      {prod && (
        <>
          <TextInput label="Who approves production" hint="A group from your sign-in provider" value={approvers} onChange={setApprovers} />
          <PhraseInput phrase={slug || 'the product name'} purpose="add production" value={typed} onChange={setTyped} />
        </>
      )}
    </Form>
  )
}

/** How the apps of the repository are doing in each of their environments. */
function FirstApps({ apps }: { apps: Schemas['GitStatus']['items'] }) {
  if (!apps.length) return <Typography>Merge the files. The app appears here within about a minute.</Typography>
  return apps.map((app) => (
    <Box key={app.path} sx={{ display: 'grid', gap: 1 }}>
      <strong>{app.application}</strong>
      {app.error && (
        <Notice tone="error" title="This app's files need a fix">
          {app.error}
        </Notice>
      )}
      {app.environments.map(({ environment, environment_tier: tier, namespace, stack, status, message }) => (
        <Row key={environment}>
          <Link href={`/n/${namespace}/s/${stack}`}>{environment}</Link>
          {tier === 'prod' && <TierBadge tier="prod" />}
          <StatusBadge status={status} />
          {message}
        </Row>
      ))}
      <Row>
        <Button href={`/p/${app.product}/a/${app.application}`}>Open the app</Button>
      </Row>
      {app.environments.some(({ environment_tier: tier, status }) => tier === 'prod' && status === 'waiting') && (
        <Typography>
          Production waits for a person. To let checks decide instead, open the production environment and turn on automatic release.
        </Typography>
      )}
    </Box>
  ))
}
