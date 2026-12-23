import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { expect, it } from 'vitest'
import { auditEvent, environment, member, namespace, policy, product, principal, repository, signInOptions, stack, target } from '../test/fixtures'
import type { Decide, World } from '../test/server'
import { address, field, fill, press, visit } from '../test/visit'

it.each(['/setup', '/admin/access', '/admin/policy', '/admin/targets'])('SET-001, D-166: only a global admin sees %s', async (path) => {
  await visit(path, { me: member('admin') })
  expect(await screen.findByText('Only a global admin can view this page.')).toBeTruthy()
  expect(within(screen.getByRole('main')).queryByRole('button')).toBeNull()
})

it('POL-010: saving the policy keeps every rule, also those without a field on the page', async () => {
  const saved = policy({ allowed_products: ['shop'], allowed_bind_prefixes: ['/srv'], allowed_registries: ['ghcr.io/acme/'], block_severity: 'high' })
  const server = await visit('/admin/policy', { policy: saved }, ({ body }) => ({ status: 200, body }))
  await screen.findByText('Ways to deploy')
  fill('Allowed registries (one per line)', 'ghcr.io/acme/\n\n r.test/ ')
  fireEvent.click(field('Allow privileged containers'))
  await press('Save policy')
  expect(await screen.findByText('Policy saved')).toBeTruthy()
  expect(server.sent).toEqual([
    { method: 'PUT', path: '/policies/global', body: { ...saved, allowed_registries: ['ghcr.io/acme/', 'r.test/'], allow_privileged: true }, csrf: 'tok' },
  ])
})

it('a role binding is for everything, a product or a namespace, and is removed after a question', async () => {
  const devs = { id: 'b1', idp_group: 'devs', namespace: null, product: 'shop', user: null, role: 'operator' } as const
  const server = await visit('/admin/access', { bindings: [devs], namespaces: [namespace()] }, ({ method }) => (method === 'DELETE' ? { status: 204 } : { status: 201, body: devs }))
  expect(await screen.findByRole('row', { name: /devs Product shop operator/ })).toBeTruthy()
  fill('Applies to', 'p:shop')
  fill('Role', 'global_admin')
  fill('IdP group', 'platform')
  await press('Add binding')
  expect(await screen.findByText('global_admin applies everywhere')).toBeTruthy()
  fill('Applies to', '')
  await press('Add binding')
  expect(await screen.findByText('Role binding added')).toBeTruthy()
  await press('Delete binding devs operator')
  await press('Delete binding')
  await waitFor(() => expect(server.sent).toHaveLength(2))
  expect(server.sent.map(({ method, path, body }) => [method, path, body])).toEqual([
    ['POST', '/role-bindings', { idp_group: 'platform', role: 'global_admin', product: null, namespace: null }],
    ['DELETE', '/role-bindings/b1', undefined],
  ])
})

it('AUTH-031, AUTH-032: a token names its owner, and the page says how to become one', async () => {
  const token = { id: 't1', name: 'ci', owner_sub: '7', owner_name: null, namespace: null, role: 'operator', expires_at: '2027-01-01T00:00:00Z', last_used_at: null, revoked_at: null } as const
  await visit('/admin/access', { tokens: [token, { ...token, id: 't2', name: 'jenkins', owner_name: 'Ann' }] })
  expect(await screen.findByRole('row', { name: /ci 7 \(has to sign in first\) all operator/ })).toBeTruthy()
  expect(screen.getByRole('row', { name: /jenkins Ann all operator/ })).toBeTruthy()
  expect(screen.getByText(/use this as owner_sub: 1092/)).toBeTruthy()
})

it('ARC-012: a cluster says whether it answers, and why not', async () => {
  const server = await visit('/admin/targets', { targets: [target({ reachable: false, sync: 'down', last_error: 'dial tcp' })] })
  expect(await screen.findByText('dial tcp')).toBeTruthy()
  expect(screen.getByText('unreachable')).toBeTruthy()
  server.emit('target.status', target())
  expect(await screen.findByText('reachable')).toBeTruthy()
  expect(screen.queryByText('dial tcp')).toBeNull()
})

const events = () => within(screen.getByRole('list', { name: 'Audit events' })).getAllByRole('listitem').map((item) => item.textContent)

it('AUD-010: new audit events come on top, and wait while somebody reads', async () => {
  const server = await visit('/audit', { audit: [auditEvent({ id: 2, action: 'two' }), auditEvent({ id: 1, action: 'one' })] })
  await screen.findByRole('list', { name: 'Audit events' })
  server.emit('audit.created', auditEvent({ id: 3, action: 'three' }))
  await waitFor(() => expect(events()[0]).toContain('three'))
  await press('Pause')
  server.emit('audit.created', auditEvent({ id: 4, action: 'four' }))
  expect(await screen.findByText('1 new event')).toBeTruthy()
  expect(events()[0]).toContain('three')
  await press('Resume')
  expect(events()[0]).toContain('four')
})

it('AUD-010: a filter also counts for live events, and "/" goes to the first one', async () => {
  const server = await visit('/audit', { audit: [auditEvent({ namespace: 'shop' })] })
  await screen.findByRole('list', { name: 'Audit events' })
  fireEvent.keyDown(document.body, { key: '/' })
  expect(document.activeElement).toBe(field('Namespace'))
  fill('Namespace', 'shop')
  await screen.findByRole('list', { name: 'Audit events' })
  server.emit('audit.created', auditEvent({ id: 2, namespace: 'pay', action: 'elsewhere' }))
  server.emit('audit.created', auditEvent({ id: 3, namespace: 'shop', action: 'here' }))
  await waitFor(() => expect(events()[0]).toContain('here'))
  expect(events().some((text) => text?.includes('elsewhere'))).toBe(false)
  await press('denied')
  expect(await screen.findByText('No audit events')).toBeTruthy()
})

/** Opens the setup guide and waits until it knows which step comes next. */
async function visitSetup(world: Partial<World>, decide?: Decide) {
  const server = await visit('/setup', world, decide)
  await screen.findByRole('button', { name: /^1\. / })
  return server
}

const EMPTY: Partial<World> = {
  products: [],
  environments: [],
  applications: [],
  stacks: [],
  namespaces: [namespace({ slug: 'shop-dev' })],
  repository: repository({ enabled: false, commit: null, web_url: null }),
  audit: [auditEvent({ action: 'auth.login', details: { groups: ['platform'] } })],
}

it('SET-002: the first product gets its namespaces and environments, and what exists already is kept', async () => {
  const server = await visitSetup(EMPTY, ({ path, body }, world) => {
    if (path === '/products') world.products = [product()]
    if (path.endsWith('/environments')) world.environments = [...world.environments, environment({ id: `e${world.environments.length}`, ...(body as object) })]
    return { status: 201, body }
  })
  fill('Product name', 'Shop')
  await press('Create product')
  expect(await screen.findByText(/3\. Create a product \(done\)/)).toBeTruthy()
  expect(server.sent.map(({ path }) => path)).toEqual(['/products', '/products/shop/environments'])
})

it('SET-002: production needs approvers and the typed name, and makes its own namespace', async () => {
  const server = await visitSetup(EMPTY, ({ body }) => ({ status: 201, body }))
  fill('Product name', 'Shop')
  fireEvent.click(field('Add a production environment'))
  await press('Create product')
  expect(await screen.findByText('Who approves production is required')).toBeTruthy()
  fill('Who approves production', 'leads')
  expect(await screen.findByText('Type "shop" to confirm')).toBeTruthy()
  expect(server.sent).toEqual([])
  fill('Type shop to add production', 'shop')
  await press('Create product')
  await waitFor(() => expect(server.sent).toHaveLength(4))
  expect(server.sent[2]).toMatchObject({ path: '/namespaces', body: { slug: 'shop-prod', environment_tier: 'prod', approver_group: 'leads' } })
  expect(server.sent[3]).toMatchObject({ body: { name: 'prod', tier: 'prod', target: 'home', namespace: 'shop-prod', confirm_prod: 'shop' } })
})

const steps = () => within(screen.getByRole('main')).getAllByRole('button', { name: /^\d\. / })
const opened = () => steps().filter((step) => step.getAttribute('aria-expanded') === 'true').map(({ textContent }) => textContent)

it('SET-006: a provider is set up with a command, and the page never takes the client secret', async () => {
  const server = await visitSetup({ ...EMPTY, audit: [], signIn: signInOptions({ provider: null }), me: principal({ auth_method: 'break_glass' }) })
  expect(opened()).toEqual(['2. Let people sign in'])
  fill('Where do people have their account?', 'Google')
  expect(screen.getByRole('region', { name: 'callback address' }).textContent).toBe(`${window.location.origin}/auth/callback`)
  fill('Workspace domain', 'acme')
  expect(screen.getByText('Write it like acme.com')).toBeTruthy()
  fill('Workspace domain', 'acme.com')
  fill('Client ID', 'c8.apps.googleusercontent.com')
  expect(screen.queryByRole('region', { name: 'sign-in command' })).toBeNull()
  fill('Group of global admins', 'platform@acme.com')
  expect(screen.getByRole('region', { name: 'sign-in command' }).textContent).toContain('"C8_BOOTSTRAP_ADMIN_GROUP":"platform@acme.com"')
  expect(document.querySelector('input[type=password]')).toBeNull()
  expect(screen.queryByLabelText(/secret/i, { selector: 'input' })).toBeNull()
  expect(server.sent).toEqual([])
})

it('SET-006: a provider that is set up is only done once somebody signed in, and a wrong group shows', async () => {
  const admins = { id: 'b1', idp_group: 'platform', namespace: null, product: null, user: null, role: 'global_admin' } as const
  const server = await visitSetup({ ...EMPTY, audit: [], bindings: [admins], me: principal({ auth_method: 'break_glass' }) })
  expect(opened()).toEqual(['2. Let people sign in'])
  expect((await screen.findByRole('link', { name: 'Sign in as yourself' })).getAttribute('href')).toBe('/auth/login')
  expect(screen.queryByLabelText('Where do people have their account?')).toBeNull()
  await press('Set it up again')
  expect(field('Where do people have their account?')).toBeTruthy()
  server.emit('audit.created', auditEvent({ id: 7, action: 'auth.login', actor_display: 'Bo', details: { groups: ['staff', 'sales'] } }))
  expect(await screen.findByText('2. Let people sign in (done)')).toBeTruthy()
  expect(opened()).toEqual(['3. Create a product'])
  await press('2. Let people sign in (done)')
  expect(await screen.findByText('Bo is not a global admin')).toBeTruthy()
  expect(screen.getByRole('region', { name: 'Groups of Bo' }).textContent).toBe('staff\nsales')
})

it('SET-006: a provider that does not answer says why, and any step can be opened', async () => {
  await visitSetup({ ...EMPTY, signIn: signInOptions({ problem: 'idp_unavailable: no such host', callback_url: 'https://c8.acme.com/auth/callback' }) })
  expect(screen.getByRole('alert').textContent).toContain('no such host')
  expect(screen.getByText('Control 8 expects people at another address')).toBeTruthy()
  await press('4. Connect GitHub')
  expect(field('Repository')).toBeTruthy()
  expect(opened()).toEqual(['2. Let people sign in', '4. Connect GitHub'])
})

it('SET-001: whoever leaves sign-in for later goes on with the step after the last one that is done', async () => {
  await visitSetup({ products: [product()], environments: [environment()], audit: [], signIn: signInOptions({ provider: null }), repository: EMPTY.repository })
  expect(steps().map(({ textContent }) => textContent)).toContain('2. Let people sign in')
  expect(opened()).toEqual(['4. Connect GitHub'])
})

it('SET-003: the page explains why GitHub cannot be read, and never takes the token', async () => {
  await visitSetup({
    repository: repository({ commit: null, error: 'the Git host answered HTTP 404' }),
    audit: [auditEvent({ action: 'auth.login' })],
  })
  expect(await screen.findByText(/HTTP 404/)).toBeTruthy()
  fill('Repository', 'acme/apps')
  expect(address(/Create token/)).toContain('target_name=acme')
  expect(document.querySelector('input[type=password]')).toBeNull()
  expect(screen.queryByLabelText(/token/i, { selector: 'input' })).toBeNull()
})

it('SET-004: the files of the first app appear once the form is complete', async () => {
  await visit('/p/shop/new')
  await screen.findByText('The app')
  fill('App name', 'Ledger')
  expect(screen.queryByText('apps/shop/ledger/app.yaml')).toBeNull()
  fill('Image', 'ghcr.io/acme/ledger')
  expect(screen.getByText('apps/shop/ledger/app.yaml')).toBeTruthy()
  expect(screen.getByText(/accessLevel: non-prod/)).toBeTruthy()
})

it('a namespace outside every product shows its apps, and an admin records one', async () => {
  const world = { namespaces: [namespace()], applications: [], stacks: [stack()] }
  const server = await visit('/n/shop', world, ({ body }) => ({ status: 201, body }))
  await screen.findByRole('link', { name: 'web' })
  await press('New asset')
  fill('Name', 'Ledger')
  fill('Managed by', 'argo')
  await press('Create asset')
  expect(await screen.findByText('Ledger recorded')).toBeTruthy()
  expect(server.sent[0]).toMatchObject({ path: '/namespaces/shop/assets', body: { slug: 'ledger', name: 'Ledger', managed_by: 'argo' } })
})
