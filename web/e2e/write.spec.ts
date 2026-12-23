import { expect, test } from '@playwright/test'
import { deployment, grant, namespace, principal, revision, stack } from '../src/test/fixtures'
import { FakeServer, type World } from '../src/test/server'
import { serve, signIn } from './kit'

test('UI-016, GRT-020: Ann asks for access, Bob sees it live and approves, she releases, and the button locks when it ends', async ({ browser, baseURL }) => {
  test.slow()
  const scene: Partial<World> = {
    environments: [],
    namespaces: [namespace({ environment_tier: 'prod', approver_group: 'leads' })],
    stacks: [stack()],
    revisions: [{ ...revision(), namespace: 'shop', stack: 'web' }],
  }
  const asked = grant({ requester: 'ann', requester_name: 'Ann' })
  const ann = new FakeServer({ ...scene, me: principal({ id: 'ann', global_admin: false, namespaces: [{ slug: 'shop', role: 'operator' }] }) }, ({ path }, world) => {
    if (path.endsWith('/deployments')) {
      world.deployments = [deployment()]
      return { status: 202, body: world.deployments[0] }
    }
    share(asked)
    tellBob('access_grant.updated', asked, 'shop')
    return { status: 201, body: asked }
  })
  const bob = new FakeServer({ ...scene, me: principal({ id: 'bob', display_name: 'Bob', global_admin: false, approver_for: ['shop'] }) }, () => {
    const active = { ...asked, status: 'active' as const, approver: 'bob', expires_at: new Date(Date.now() + 12_000).toISOString() }
    share(active)
    tellAnn('access_grant.updated', active, 'shop')
    return { status: 200, body: active }
  })
  const share = (latest: World['grants'][number]) => [ann, bob].forEach(({ world }) => (world.grants = [latest]))
  const hers = await browser.newPage({ baseURL })
  const his = await browser.newPage({ baseURL })
  const tellAnn = await serve(hers, ann)
  const tellBob = await serve(his, bob)

  await his.goto('/approvals')
  await expect(his.getByText('No requests waiting.')).toBeVisible()
  await hers.goto('/n/shop/s/web/revisions/1')
  const deploy = hers.getByRole('button', { name: 'Deploy revision 1' })
  await expect(deploy).toBeDisabled()
  await hers.getByRole('link', { name: 'Request prod access' }).click()
  await hers.getByLabel('Reason').fill('Release 1.4 of web')
  await hers.getByRole('button', { name: 'Request access' }).click()
  await expect(hers.getByRole('heading', { name: 'My production access' })).toBeVisible()
  await hers.goBack()
  await hers.goBack()
  await expect(hers.getByText('Awaiting approval')).toBeVisible()

  await his.getByRole('button', { name: 'Approve Ann for shop' }).click()
  await expect(his.getByText('No requests waiting.')).toBeVisible()
  expect(bob.sent).toEqual([{ method: 'POST', path: '/access-grants/agr_1/approve', body: { duration_minutes: 60 }, csrf: 'tok' }])

  await expect(hers.getByText('Prod access active')).toBeVisible()
  await deploy.click()
  await hers.getByRole('radio', { name: /^Managed rollout/ }).check()
  await hers.getByLabel('Type shop to confirm this production deploy').fill('shop')
  await hers.getByRole('button', { name: 'Deploy rev 1 to PROD — Managed rollout' }).click()
  await expect(hers.getByRole('heading', { name: 'Release web to shop' })).toBeVisible()
  await hers.goBack()
  await expect(deploy).toBeDisabled({ timeout: 20_000 })
  await expect(hers.getByRole('link', { name: 'Request prod access' })).toBeVisible()
})

/** The only tests that change the shared database. They run one after the other. */
test.describe('against the real API', () => {
  let post: Awaited<ReturnType<typeof signIn>>
  const create = (slug: string) => post('/namespaces', { slug, display_name: slug, environment_tier: 'non-prod' })

  test.beforeEach(async ({ page }) => {
    post = await signIn(page)
    await create('wshop')
  })

  test('an app is recorded, approvers are set, and a change without the token of the session is refused (UI-002)', async ({ page }) => {
    await page.goto('/n/wshop')
    const record = async (name: string) => {
      await page.getByRole('button', { name: 'New asset' }).click()
      await page.getByLabel('Name', { exact: true }).fill(name)
      await page.getByRole('button', { name: 'Create asset' }).click()
    }
    await record('Web app')
    await expect(page.getByRole('link', { name: 'Web app' })).toBeVisible()
    await page.getByRole('tab', { name: 'Settings' }).click()
    await page.getByRole('textbox', { name: 'Approver group' }).fill('wshop-approvers')
    await page.getByRole('button', { name: 'Save' }).click()
    await expect(page.getByText('Approver group: wshop-approvers').first()).toBeVisible()

    await page.route('**/api/v1/namespaces/wshop/assets', (route) => {
      const { 'x-csrf-token': token, ...headers } = route.request().headers()
      return route.continue({ headers })
    })
    await record('Second')
    await expect(page.getByText(/csrf_failed/)).toBeVisible()
    await expect(page.getByRole('link', { name: 'Second' })).toHaveCount(0)
  })

  test('AUD-010: a new audit event comes on top, and waits while the list is paused', async ({ page }) => {
    await page.goto('/audit')
    await expect(page.getByText('Connected')).toBeVisible()
    await page.getByLabel('Action').fill('namespace.create')
    const events = page.getByRole('list', { name: 'Audit events' }).getByRole('listitem')
    await expect(events.first()).toContainText('namespace.create')
    const before = await events.count()
    await create('live-a')
    await expect(events).toHaveCount(before + 1)
    await page.getByRole('button', { name: 'Pause' }).click()
    await create('live-b')
    await expect(page.getByText('1 new event')).toBeVisible()
    await expect(events).toHaveCount(before + 1)
    await page.getByRole('button', { name: 'Resume' }).click()
    await expect(events).toHaveCount(before + 2)
  })

  test('a role binding is added and removed, and the policy is saved', async ({ page }) => {
    await page.goto('/admin/access')
    await page.getByLabel('IdP group').fill('wshop-devs')
    await page.getByLabel('Applies to').selectOption('n:wshop')
    await page.getByLabel('Role', { exact: true }).selectOption('operator')
    await page.getByRole('button', { name: 'Add binding' }).click()
    const binding = page.getByRole('rowheader', { name: 'wshop-devs' })
    await expect(binding).toBeVisible()
    await page.getByRole('button', { name: 'Delete binding wshop-devs operator' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Delete binding' }).click()
    await expect(binding).toHaveCount(0)
    await page.goto('/admin/policy')
    await page.getByLabel('Allowed registries (one per line)').fill('ghcr.io/acme/')
    await page.getByRole('button', { name: 'Save policy' }).click()
    await expect(page.getByText('Policy saved')).toBeVisible()
    await page.reload()
    await expect(page.getByLabel('Allowed registries (one per line)')).toHaveValue('ghcr.io/acme/')
  })
})
