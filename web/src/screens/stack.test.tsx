import { cleanup, screen, waitFor, within } from '@testing-library/react'
import { expect, it } from 'vitest'
import { application, deployment, failedScan, git, grant, inMinutes, member, principal, revision, service, stack } from '../test/fixtures'
import { refusal, type Decide, type World } from '../test/server'
import { address, button, click, field, fill, press, visit } from '../test/visit'

const PAGE = '/n/shop/s/web'
const started = deployment({ id: 'd5', status: 'running' })

/** Accepts every release. */
const accept: Decide = (_, world) => {
  world.deployments = [started]
  return { status: 202, body: started }
}

const withRevision = (part: Parameters<typeof revision>[0] = {}): Pick<World, 'revisions'> => ({
  revisions: [{ ...revision({ number: 3, ...part }), namespace: 'shop', stack: 'web' }],
})

const active = (minutes: number) => grant({ requester: 'u1', status: 'active', expires_at: inMinutes(minutes) })

it('UI-010, UI-011, UI-012, UI-003: the stack page shows tier, profile and live copies, and never runs what it is given', async () => {
  const evil = '<script>alert(1)</script>'
  const server = await visit(PAGE, { stacks: [stack({ services: [service({ name: evil })] })] })
  expect(await screen.findByText(evil)).toBeTruthy()
  expect(document.querySelector('main script')).toBeNull()
  expect(document.title).toContain('[PROD] [ROLLOUT]')
  const main = within(screen.getByRole('main'))
  expect(main.getByText('PROD')).toBeTruthy()
  expect(main.getAllByText('Managed rollout').length).toBeGreaterThan(0)
  expect(main.getByText('3/3', { selector: 'td' })).toBeTruthy()

  server.emit('stack.updated', stack({ rollout_frozen: true, services: [service({ name: evil, desired_replicas: 5, ready_replicas: 2 })] }), 'shop')
  expect(await main.findByText('2/5', { selector: 'td' })).toBeTruthy()
  expect(main.getByRole('alert').textContent).toMatch(/Automatic updates stopped/)
})

it('what differs in the cluster is named, and a draft claims nothing about it', async () => {
  const drift = [{ kind: 'image_mismatch', service: 'Deployment/api', expected: 'r/api:1', actual: 'r/api:9', message: 'r/api:9 runs' } as const]
  await visit(PAGE, { stacks: [stack({ drift, health: 'drifted' })] })
  expect(await screen.findByText('Another image runs')).toBeTruthy()
  expect(screen.queryByText(/matches the desired revision/)).toBeNull()
})

it('a draft claims nothing about the cluster, and deleting it leads back to its app', async () => {
  const draft = stack({ state: 'draft', health: 'unknown', services: [], product: 'shop', asset: 'cart' })
  const server = await visit(PAGE, { stacks: [draft], applications: [application()] }, () => ({ status: 204 }))
  expect(await screen.findByText('No workloads')).toBeTruthy()
  expect(screen.queryByText(/matches the desired revision/)).toBeNull()
  await click(screen.getByRole('tab', { name: 'Settings' }))
  await press('Delete draft')
  fill('Reason', 'not needed')
  await press('Delete draft')
  expect(await screen.findByRole('heading', { name: 'Cart', level: 1 })).toBeTruthy()
  expect(server.sent[0]).toMatchObject({ method: 'DELETE', path: '/namespaces/shop/stacks/web', body: { reason: 'not needed', confirm_environment_tier: 'prod' } })
})

it('UI-016: production buttons unlock when a grant starts and lock again when it ends, without a reload', async () => {
  const server = await visit(PAGE, { stacks: [stack()] })
  await click(await screen.findByRole('tab', { name: 'Settings' }))
  const teardown = button('Teardown')
  const image = button('Update image of Deployment/api api')
  expect([teardown.disabled, image.disabled]).toEqual([true, true])
  server.world.grants = [active(1.2 / 60)]
  server.emit('access_grant.updated', server.world.grants[0], 'shop')
  await waitFor(() => expect([teardown.disabled, image.disabled]).toEqual([false, false]))
  await waitFor(() => expect(teardown.disabled).toBe(true), { timeout: 4000 })
})

it.each([
  ['a break-glass session is never held up', { me: principal({ auth_method: 'break_glass' }), stacks: [stack()] }],
  ['non-prod needs no access', { stacks: [stack({ environment_tier: 'non-prod' })] }],
])('UI-016, UI-018: %s', async (_, world) => {
  await visit(PAGE, world)
  await click(await screen.findByRole('tab', { name: 'Settings' }))
  expect(button('Teardown').disabled).toBe(false)
})

it('UI-014: a teardown needs a reason and the namespace, and an image update keeps the name of the image', async () => {
  const server = await visit(PAGE, { stacks: [stack()], grants: [active(30)] }, accept)
  await click(await screen.findByRole('tab', { name: 'Settings' }))
  await press('Teardown')
  await press('Tear down')
  expect(await screen.findByText('Reason is required')).toBeTruthy()
  fill('Reason', 'retired')
  await press('Tear down')
  expect(await screen.findByText('Type "shop" to confirm')).toBeTruthy()
  await press('Close dialog')

  await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  await press('Update image of Deployment/api api')
  fill('Version', '2')
  fill('Reason', 'fix')
  fill('Type shop to confirm', 'shop')
  await press('Update image on PROD')
  expect(await screen.findByRole('heading', { name: 'Release web to shop' })).toBeTruthy()
  expect(server.sent.map(({ path, body }) => [path, body])).toEqual([
    [
      '/namespaces/shop/stacks/web/image-updates',
      { workload: 'Deployment/api', container: 'api', image: 'r/api:2', reason: 'fix', confirm_environment_tier: 'prod' },
    ],
  ])
})

it('REL-001, D-160: an automatic release asks for no access, and an app from Git cannot be changed here', async () => {
  await visit(PAGE, { stacks: [stack({ release_mode: 'automatic', git: git({ path: 'apps/shop/web', status: 'blocked', message: '1 known vulnerability.' }) })] })
  expect(await screen.findByText('Git: blocked')).toBeTruthy()
  await waitFor(() => expect(address('Open the folder')).toBe('https://git.test/tree/main/apps/shop/web'))
  expect(screen.queryByText(/Request prod access/)).toBeNull()
  expect(screen.queryByRole('link', { name: 'New revision' })).toBeNull()
  expect(screen.queryByRole('tab', { name: 'Settings' })).toBeNull()
})

it('UI-013, UI-014, UI-002: a deploy to production names the profile, types the namespace and accepts that nothing rolls back', async () => {
  const server = await visit(`${PAGE}/revisions/3`, { stacks: [stack()], grants: [active(30)], ...withRevision({ safety_profile: 'as_is' }) }, accept)
  await waitFor(() => expect(button('Deploy revision 3').disabled).toBe(false))
  await press('Deploy revision 3')
  expect(screen.getByText('Safety profile changes: Managed rollout → As-is')).toBeTruthy()

  const deploy = 'Deploy rev 3 to PROD — As-is'
  await press(deploy)
  expect(await screen.findByText(/Choose the safety profile/)).toBeTruthy()
  await click(screen.getByRole('radio', { name: /^As-is/ }))
  expect(await screen.findByText(/Type "shop"/)).toBeTruthy()
  fill('Type shop to confirm this production deploy', 'shop')
  expect(await screen.findByText(/Confirm that there is no automatic rollback/)).toBeTruthy()
  expect(server.sent).toEqual([])
  await click(field('I understand there is no automatic rollback'))
  await press(deploy)
  expect(await screen.findByText('Release requested')).toBeTruthy()
  expect(server.sent).toEqual([
    {
      method: 'POST',
      path: '/namespaces/shop/stacks/web/deployments',
      body: { revision: 3, confirm_safety_profile: 'as_is', confirm_environment_tier: 'prod' },
      csrf: 'tok',
    },
  ])
})

it('REL-004, REL-007: a blocked release shows its findings, and an exception repeats the same request with the reason', async () => {
  const decide: Decide = ({ body }, world) => {
    if (body && typeof body === 'object' && 'scan_exception' in body) return accept({ method: '', path: '', body, csrf: null }, world)
    return refusal(422, { code: 'image_vulnerable', detail: '1 known vulnerability.', checks: [failedScan] })
  }
  const server = await visit(`${PAGE}/revisions/3`, { stacks: [stack({ release_mode: 'automatic' })], ...withRevision() }, decide)
  await click(await screen.findByRole('button', { name: 'Deploy revision 3' }))
  expect(screen.getByText(/No grant and no approver needed/)).toBeTruthy()
  await click(screen.getByRole('radio', { name: /^Managed rollout/ }))
  fill('Type shop to confirm this production deploy', 'shop')
  await press(/^Deploy rev 3/)
  expect(await screen.findByText('Release blocked')).toBeTruthy()
  expect(screen.getByText(/1 critical/)).toBeTruthy()
  await press('Ask for an exception')
  expect(await screen.findByText('A reason is required')).toBeTruthy()
  fill('Why is this acceptable?', 'not reachable')
  await press('Ask for an exception')
  await waitFor(() => expect(server.sent).toHaveLength(2))
  expect(server.sent[1].body).toEqual({
    revision: 3,
    confirm_safety_profile: 'managed_rollout',
    confirm_environment_tier: 'prod',
    scan_exception: 'not reachable',
  })
})

it('GRT-030: a release that the server refuses for lack of access leads to the form for it', async () => {
  const scope = { target: 'home', namespace: 'shop', product: 'unassigned', environment: null }
  await visit(`${PAGE}/revisions/3`, { stacks: [stack()], grants: [active(30)], ...withRevision() }, () => refusal(403, { code: 'grant_required', scope }))
  await waitFor(() => expect(button('Deploy revision 3').disabled).toBe(false))
  await press('Deploy revision 3')
  await click(screen.getByRole('radio', { name: /^Managed rollout/ }))
  fill('Type shop to confirm this production deploy', 'shop')
  await press(/^Deploy rev 3/)
  expect(await screen.findByRole('heading', { name: 'Request access', level: 1 })).toBeTruthy()
})

it('a viewer reads a revision and cannot deploy it', async () => {
  const me = member('viewer', { memberships: [], namespaces: [{ slug: 'shop', role: 'viewer' }] })
  await visit(`${PAGE}/revisions/3`, { me, stacks: [stack()], ...withRevision() })
  expect(await screen.findByText('No violations.')).toBeTruthy()
  expect(screen.queryByRole('button', { name: /Deploy/ })).toBeNull()
})

it('a draft of a revision survives leaving the page, and violations show next to it', async () => {
  const violations = [{ rule: 'registry_not_allowed', message: 'nope' }]
  const world = { stacks: [stack()] }
  const first = await visit(`${PAGE}/revisions/new`, world)
  fill('Manifests (YAML)', 'kind: Pod')
  fill('Safety profile', 'as_is')
  expect(first.sent).toEqual([])
  cleanup()

  await visit(`${PAGE}/revisions/new`, world, () => refusal(422, { code: 'invalid_manifests', violations }))
  expect(field('Manifests (YAML)').value).toBe('kind: Pod')
  expect(screen.getByText(/what you wrote here earlier/)).toBeTruthy()
  await press('Create revision')
  expect(await screen.findByText('registry_not_allowed: nope')).toBeTruthy()
  expect(field('Manifests (YAML)').value).toBe('kind: Pod')
  await press('Start over')
  expect(field('Manifests (YAML)').value).toBe('')
})

it('a revision that starts from another one remembers which, and is opened once it is saved', async () => {
  const saved = { ...revision({ id: 'r4', number: 4 }), namespace: 'shop', stack: 'web' }
  const server = await visit(`${PAGE}/revisions/new?from=3`, { stacks: [stack()], ...withRevision({ database_services: ['Deployment/db'] }) }, (_, world) => {
    world.revisions = [saved, ...world.revisions]
    return { status: 201, body: saved }
  })
  await screen.findByText('How to deploy')
  fill('Manifests (YAML)', 'image: r/api:2')
  await press('Create revision')
  expect(await screen.findByRole('heading', { name: 'Revision 4' })).toBeTruthy()
  expect(server.sent[0].body).toEqual({
    safety_profile: 'managed_rollout',
    manifests: 'image: r/api:2',
    digest_poll: false,
    base_revision: 3,
    rollout_timeout_seconds: 300,
    database_services: ['Deployment/db'],
  })
  expect(sessionStorage).toHaveLength(0)
})
