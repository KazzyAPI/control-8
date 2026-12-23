import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { expect, it } from 'vitest'
import type { Schemas } from '../api/client'
import { application, deployment, environment, git, grant, inMinutes, MANIFEST, member, namespace, principal, product, repository, revision, stack, target } from '../test/fixtures'
import { FakeServer, type Decide, type World } from '../test/server'
import { address, button, click, field, fill, press, visit } from '../test/visit'

const { stacks: SHOP_STACKS } = new FakeServer().world
const BROKEN: Schemas['GitStatus']['items'][number] = { product: 'shop', application: 'broken', path: 'apps/shop/broken', error: 'name is required', environments: [] }

/** The app as Git sees it, with other facts about its version. */
const inGit = (part: Partial<Schemas['GitState']>): Partial<World> => ({
  stacks: SHOP_STACKS.map((it) => ({ ...it, git: { ...git(), ...it.git, ...part } })),
})

it('UI-061: the front page is products only: a card each with the worst state', async () => {
  await visit('/', { repository: repository({ items: [BROKEN] }) })
  const card = await within(await screen.findByRole('list', { name: 'Products' })).findByRole('link', { name: /Shop/ })
  expect(card.getAttribute('href')).toBe('/p/shop')
  expect(card.textContent).toBe('Shop1 app1 needs a fix')
  expect(screen.queryByText('prod')).toBeNull()
  expect(screen.queryByText('Other apps')).toBeNull()
})

it.each([
  ['an admin starts the setup', principal(), 'Start setup'],
  ['an approver goes to the approvals', principal({ global_admin: false, approver_for_products: ['shop'] }), 'Open approvals'],
])('UI-061: without products %s', async (_, me, next) => {
  await visit('/', { me, products: [] })
  expect(await screen.findByRole('link', { name: next })).toBeTruthy()
})

it('D-166: somebody without access learns whom to ask', async () => {
  await visit('/', { me: principal({ global_admin: false }), products: [] })
  expect(await screen.findByText(/Ask an owner or an admin/)).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'New product' })).toBeNull()
})

it('UI-062: a product shows version and state per environment, marks as-is, and names broken YAML', async () => {
  await visit('/p/shop', { repository: repository({ items: [BROKEN] }) })
  const row = await screen.findByRole('row', { name: /Cart/ })
  expect(within(row).getByText('Live')).toBeTruthy()
  expect(within(row).getByText('Ready to release')).toBeTruthy()
  expect(within(row).getAllByText('No automatic rollback')).toHaveLength(1)
  expect(screen.getByText('One app has a problem in its YAML')).toBeTruthy()
})

it('a new product opens empty', async () => {
  const server = await visit('/', {}, (_, world) => {
    world.products = [...world.products, product({ id: 'p2', slug: 'billing', name: 'Billing' })]
    return { status: 201, body: world.products.at(-1) }
  })
  await press('New product')
  fill('Name', 'Billing')
  await press('Create product')
  expect(await screen.findByRole('heading', { name: 'Billing', level: 1 })).toBeTruthy()
  expect(await screen.findByText('No apps yet')).toBeTruthy()
  expect(server.sent).toEqual([{ method: 'POST', path: '/products', body: { slug: 'billing', name: 'Billing' }, csrf: 'tok' }])
})

/** What Git prepared for production, and what ran in development. */
const RELEASES: Partial<World> = {
  revisions: [
    { ...revision({ number: 1, git_commit: 'abcdef1234567' }), namespace: 'shop-dev', stack: 'cart' },
    { ...revision({ id: 'r2', number: 2, safety_profile: 'as_is', manifests_input: 'image: r/api:2' }), namespace: 'shop-prod', stack: 'cart' },
  ],
  deployments: [deployment({ namespace: 'shop-dev', stack: 'cart', environment: 'dev', requested_by: 'git' })],
}

it('UI-063: the app page gives the one next step: request access without a grant, release with one', async () => {
  await visit('/p/shop/a/cart', RELEASES)
  expect(await screen.findByText('Next: 2.')).toBeTruthy()
  expect(address('Request access')).toBe('/access/request?namespace=shop-prod&target=home')
  expect(screen.queryByRole('button', { name: 'Release to prod' })).toBeNull()
  expect(address('Edit the YAML')).toBe('https://git.test/tree/main/apps/shop/cart')
  expect(await screen.findByText('abcdef1')).toBeTruthy()
})

it('UI-063, UI-014: with a grant the release needs the namespace typed out, and sends what was shown', async () => {
  const mine = grant({ requester: 'u1', namespace: 'shop-prod', status: 'active', expires_at: inMinutes(50) })
  const started = deployment({ id: 'd9', namespace: 'shop-prod', stack: 'cart', status: 'running' })
  const server = await visit('/p/shop/a/cart', { ...RELEASES, grants: [mine] }, (_, world) => {
    world.deployments = [...world.deployments, started]
    return { status: 202, body: started }
  })
  await click(await screen.findByRole('button', { name: 'Release to prod' }))
  expect(screen.getByText('This version has no automatic rollback.')).toBeTruthy()
  await press('Release')
  expect(await screen.findByText('Type "shop-prod" to confirm')).toBeTruthy()
  fill('Type shop-prod to confirm', 'shop-prod')
  await press('Release')
  expect(await screen.findByRole('heading', { name: 'Release cart to shop-prod' })).toBeTruthy()
  expect(server.sent.map(({ path, body }) => [path, body])).toEqual([
    ['/namespaces/shop-prod/stacks/cart/deployments', { revision: 2, confirm_safety_profile: 'as_is', confirm_environment_tier: 'prod' }],
  ])
})

it('UI-063: a viewer sees the state, and no button that the server would refuse', async () => {
  await visit('/p/shop/a/cart', { ...RELEASES, me: member('viewer') })
  expect(await screen.findByText('Ready to release')).toBeTruthy()
  expect(within(screen.getByRole('main')).queryByRole('button')).toBeNull()
  expect(screen.queryByRole('link', { name: 'Request access' })).toBeNull()
})

it('UI-063: the app page survives a release going live while it is open', async () => {
  const server = await visit('/p/shop/a/cart', RELEASES)
  expect(await screen.findByText('Ready to release')).toBeTruthy()
  server.emit('stack.updated', { ...SHOP_STACKS[1], safety_profile: 'managed_rollout', git: git() }, 'shop-prod')
  await waitFor(() => expect(screen.getAllByText('Live')).toHaveLength(2))
})

const TWO_CLUSTERS = { targets: [target(), target({ id: 't2', name: 'live', environment_tier: 'prod' })] }

it('UI-069, D-168: a developer adds an environment without choosing a namespace or a production cluster', async () => {
  const qa = environment({ id: 'e3', name: 'qa', namespace: 'shop-qa' })
  const server = await visit('/p/shop/a/cart', { ...TWO_CLUSTERS, me: member('operator') }, () => ({ status: 201, body: qa }))
  await click(await screen.findByRole('button', { name: 'Add environment' }))
  fill('Name', 'QA')
  expect(screen.getByText('Runs in its own namespace, shop-qa')).toBeTruthy()
  expect(screen.queryByLabelText('Cluster')).toBeNull()
  expect(screen.queryByLabelText('Existing namespace (optional)')).toBeNull()
  await press('Add environment')
  expect(await screen.findByText(/^qa is ready\. Add this to/)).toBeTruthy()
  expect(server.sent.map(({ path, body }) => [path, body])).toEqual([['/products/shop/environments', { name: 'qa', target: 'home', tier: 'non-prod' }]])
})

it('UI-069, D-168: production is for a global admin, who names the approvers and types the product', async () => {
  const live = environment({ id: 'e3', name: 'live', namespace: 'shop-live', tier: 'prod', effective_tier: 'prod' })
  const server = await visit('/p/shop/a/cart', TWO_CLUSTERS, () => ({ status: 201, body: live }))
  await click(await screen.findByRole('button', { name: 'Add environment' }))
  fill('Name', 'Live')
  await click(field('Production'))
  await press('Add environment')
  expect(await screen.findByText('Type "shop" to confirm')).toBeTruthy()
  fill('Type shop to add production', 'shop')
  await press('Add environment')
  await waitFor(() => expect(server.sent).toHaveLength(2))
  expect(server.sent[0]).toMatchObject({ path: '/namespaces', body: { slug: 'shop-live', environment_tier: 'prod', approver_group: 'leads' } })
  expect(server.sent[1].body).toEqual({ name: 'live', tier: 'prod', target: 'live', namespace: 'shop-live', confirm_prod: 'shop' })
  expect(await screen.findByText(/lets this app into production/)).toBeTruthy()
})

it('D-169: a version is released from the page when the YAML leaves the tag out', async () => {
  const accepted: Schemas['Release'] = { environment: 'dev', version: '1.5', status: 'waiting', revision: null, message: null, deployment_id: null, deployment_status: null }
  const server = await visit('/p/shop/a/cart', { ...inGit({ version: '1.4' }), me: member('operator') }, () => ({ status: 202, body: accepted }))
  await click((await screen.findAllByRole('button', { name: 'Release a version' }))[0])
  fill('Version', 'latest')
  expect(screen.getByText('latest is not a version')).toBeTruthy()
  fill('Version', '1.5')
  await press('Release version')
  expect(await screen.findByText('Version 1.5 accepted')).toBeTruthy()
  expect(server.sent[0]).toMatchObject({ method: 'PUT', path: '/products/shop/applications/cart/environments/dev/release', body: { version: '1.5' } })
})

it('D-169: a version that is written in the YAML is changed there', async () => {
  await visit('/p/shop/a/cart', inGit({ version: null }))
  await click((await screen.findAllByRole('button', { name: 'Change version' }))[0])
  expect(screen.getByText(/version is written in the YAML/)).toBeTruthy()
})

it('D-168: an app that its YAML keeps out of production offers no way in', async () => {
  await visit('/p/shop/a/cart', inGit({ version: '1.4', status: 'locked', message: 'Set accessLevel: prod in apps/shop/cart/app.yaml and merge.' }))
  expect((await screen.findAllByText('Non-prod only')).length).toBeGreaterThan(0)
  expect(screen.queryByRole('button', { name: 'Release a version' })).toBeNull()
  expect(screen.queryByRole('link', { name: 'Request access' })).toBeNull()
})

it('D-170: connecting a pipeline shows the lines and the workflow for the chosen environments', async () => {
  await visit('/p/shop/a/cart')
  await click(await screen.findByRole('button', { name: 'GitHub Actions' }))
  expect(screen.queryByText(/id-token/)).toBeNull()
  fill('Repository that builds the image', 'acme/cart')
  expect(screen.getByText(/repository: acme\/cart, environments: \[dev\]/)).toBeTruthy()
  expect(screen.getByText(/id-token: write/)).toBeTruthy()
  await click(field('prod (production)'))
  expect(screen.getByText(/environments: \[dev, prod\]/)).toBeTruthy()
  expect(screen.getByText(/Production keeps its rules/)).toBeTruthy()
})

const BY_HAND: Partial<World> = { repository: repository({ enabled: false, web_url: null, commit: null }), applications: [application()], stacks: [] }

it('D-156, D-176: without a repository an app is recorded in one step, and its page deploys it', async () => {
  const placed = stack({ id: 'c', product: 'shop', asset: 'ledger', slug: 'ledger', environment: 'dev', namespace: 'shop-dev', environment_tier: 'non-prod', state: 'draft' })
  const started = deployment({ id: 'd7', namespace: 'shop-dev', stack: 'ledger', environment: 'dev', environment_tier: 'non-prod' })
  const decide: Decide = ({ path }, world) => {
    if (path.endsWith('/applications')) {
      world.applications = [application({ id: 'app2', slug: 'ledger', name: 'Ledger', image_repo: 'ghcr.io/acme/ledger' })]
      return { status: 201, body: world.applications[0] }
    }
    if (path.endsWith('/stacks')) return { status: 201, body: placed }
    if (path.endsWith('/revisions')) return { status: 201, body: revision() }
    world.deployments = [started]
    return { status: 202, body: started }
  }
  const server = await visit('/p/shop/environments', BY_HAND, decide)
  await click(await screen.findByRole('button', { name: 'New app' }))
  fill('Name', 'Ledger')
  fill('Image', 'ghcr.io/acme/ledger')
  await press('Record app')
  expect(await screen.findByRole('heading', { name: 'Ledger', level: 1 })).toBeTruthy()

  await click((await screen.findAllByRole('button', { name: 'Deploy here' }))[0])
  fireEvent.change(await screen.findByLabelText('Version'), { target: { value: '1.0' } })
  await press('Deploy 1.0')
  expect(await screen.findByRole('heading', { name: 'Release ledger to dev' })).toBeTruthy()
  expect(server.sent.map(({ path }) => path)).toEqual([
    '/products/shop/applications',
    '/products/shop/applications/ledger/stacks',
    '/namespaces/shop-dev/stacks/ledger/revisions',
    '/namespaces/shop-dev/stacks/ledger/deployments',
  ])
  expect(server.sent[2].body).toMatchObject({ safety_profile: 'managed_rollout', manifests: expect.stringContaining('image: ghcr.io/acme/ledger:1.0') })
})

const RUNNING: Partial<World> = {
  ...BY_HAND,
  stacks: [stack({ product: 'shop', asset: 'cart', slug: 'cart', environment: 'dev', namespace: 'shop-dev', environment_tier: 'non-prod' })],
  revisions: [{ ...revision({ number: 3, manifests_input: MANIFEST, database_services: ['Deployment/db'] }), namespace: 'shop-dev', stack: 'cart' }],
}

it.each([
  ['a new version changes only the tag of the last revision', '2', ['revisions', 'deployments']],
  ['a version that a revision has already is not saved again', '1', ['deployments']],
])('D-154: %s', async (_, version, asked) => {
  const started = deployment({ namespace: 'shop-dev', stack: 'cart' })
  const server = await visit('/p/shop/e/dev', RUNNING, ({ path }) =>
    path.endsWith('/revisions') ? { status: 201, body: revision({ number: 4 }) } : { status: 202, body: started },
  )
  await click(await screen.findByRole('button', { name: 'Deploy Cart' }))
  expect((await screen.findByLabelText<HTMLInputElement>('Version')).value).toBe('1')
  fill('Version', version)
  await press(`Deploy ${version}`)
  await waitFor(() => expect(server.sent.map(({ path }) => path.split('/').at(-1))).toEqual(asked))
  if (version === '2') {
    expect(server.sent[0].body).toEqual({
      safety_profile: 'managed_rollout',
      manifests: MANIFEST.replace('r/api:1', 'r/api:2'),
      base_revision: 3,
      database_services: ['Deployment/db'],
    })
  }
})

it('D-151: outside every product, namespaces are the environments, and production asks for access first', async () => {
  await visit('/p/unassigned/environments', {
    ...BY_HAND,
    applications: [application({ product: 'unassigned', slug: 'ledger', name: 'Ledger', namespace: 'pay' })],
    namespaces: [namespace({ slug: 'pay', display_name: 'Payments', environment_tier: 'prod' }), namespace({ id: 'n2', slug: 'shop-dev', display_name: 'Taken' })],
    stacks: [stack({ slug: 'ledger', asset: 'ledger', namespace: 'pay' })],
  })
  await click(await screen.findByRole('link', { name: 'Payments' }))
  expect(await screen.findByRole('heading', { name: 'Payments', level: 1 })).toBeTruthy()
  expect(screen.queryByRole('link', { name: 'Taken' })).toBeNull()
  await click(await screen.findByRole('button', { name: 'Deploy Ledger' }))
  expect(await screen.findByRole('link', { name: 'Request prod access' })).toBeTruthy()
  expect(screen.getByText(/Someone else has to approve this/)).toBeTruthy()
  expect(screen.queryByLabelText('Version')).toBeNull()
})

it('D-158: only a global admin leaves releases to the checks, after typing the product', async () => {
  const server = await visit('/p/shop/e/prod', {}, (_, world) => ({ status: 200, body: world.environments[1] }))
  await click(await screen.findByRole('button', { name: 'Turn on automatic release' }))
  await press('Turn on')
  expect(await screen.findByText('Type "shop" to confirm')).toBeTruthy()
  fill('Type shop to confirm', 'shop')
  await press('Turn on')
  expect(await screen.findByText('Automatic release is on')).toBeTruthy()
  expect(server.sent[0]).toMatchObject({ method: 'PATCH', path: '/products/shop/environments/prod', body: { release_mode: 'automatic' } })
})

it('D-158: an admin of the product can only ask for people again', async () => {
  const environments = [environment({ name: 'prod', effective_tier: 'prod', release_mode: 'automatic' })]
  await visit('/p/shop/e/prod', { environments, me: member('admin') })
  expect(await screen.findByRole('button', { name: 'Require approval' })).toBeTruthy()
  expect(screen.queryByRole('button', { name: 'Turn on automatic release' })).toBeNull()
})

it('an environment is removed after a question, and only its admin can', async () => {
  const server = await visit('/p/shop/environments', {}, () => ({ status: 204 }))
  await click(await screen.findByRole('button', { name: 'Actions for dev' }))
  await click(await screen.findByRole('menuitem', { name: 'Remove environment' }))
  expect(await screen.findByText(/namespace shop-dev stays in the cluster/)).toBeTruthy()
  await click(button('Remove environment'))
  await waitFor(() => expect(server.sent.map(({ method, path }) => `${method} ${path}`)).toEqual(['DELETE /products/shop/environments/dev']))
})
