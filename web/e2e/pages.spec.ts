import { expect, test, type Page } from '@playwright/test'
import { PROVIDERS } from '../src/domain/signIn'
import {
  application,
  auditEvent,
  deployment,
  failedScan,
  grant,
  inMinutes,
  MANIFEST,
  namespace,
  principal,
  revision,
  rollout,
  service,
  signInOptions,
  stack,
  target,
  user,
} from '../src/test/fixtures'
import { FakeServer, refusal, type World } from '../src/test/server'
import { choose, expectAccessible, expectFits, serve, THEMES } from './kit'

/** These pages only read from a fake server, so they can be looked at side by side. */
test.describe.configure({ mode: 'parallel', timeout: 120_000 })

const mine = (place: string) => grant({ id: `agr_${place}`, requester: 'u1', requester_name: 'Ann', namespace: place, status: 'active', expires_at: inMinutes(50) })

/** A world in which every page has something to show, also things that went wrong. */
const busy = (): Partial<World> => {
  const drift: ReturnType<typeof stack>['drift'] = [
    { kind: 'image_mismatch', service: 'Deployment/api', expected: 'r/api:1', actual: 'r/api:9', message: 'Deployment/api runs r/api:9 instead of r/api:1.' },
  ]
  return {
    me: principal({ break_glass_until: inMinutes(50) }),
    applications: [application({ git_path: 'apps/shop/cart' }), application({ id: 'app2', product: 'unassigned', namespace: 'shop', slug: 'web', name: 'Web' })],
    members: [
      { user: user(), role: 'admin', via: 'owner', group: null },
      { user: user({ id: 'u2', display_name: 'Bo Li' }), role: 'operator', via: 'group', group: 'devs' },
    ],
    users: [user(), user({ id: 'u2', display_name: 'Bo Li' })],
    namespaces: [namespace({ environment_tier: 'prod', approver_group: 'leads' })],
    stacks: [...new FakeServer().world.stacks, stack({ drift, health: 'drifted', rollout_frozen: true, services: [service(), service({ name: 'StatefulSet/db', is_database: true })] })],
    revisions: [
      ...[1, 2].map((number) => ({ ...revision({ id: `r${number}`, number, manifests_input: MANIFEST }), namespace: 'shop', stack: 'web' })),
      { ...revision({ id: 'c2', number: 2, safety_profile: 'as_is' }), namespace: 'shop-prod', stack: 'cart' },
    ],
    diff: '--- revision 1\n+++ revision 2\n@@ -1,2 +1,2 @@\n-image: r/api:0\n+image: r/api:1\n replicas: 2\n',
    deployments: [
      deployment({ revision: 2 }),
      deployment({ id: 'd2', status: 'failed', error: 'image_vulnerable: 1 known vulnerability.', checks: [failedScan], release_mode: 'automatic', rollout: null }),
      deployment({ id: 'd3', status: 'pending_approval', requested_by: 'u2', requested_by_name: 'Bo Li', rollout: null, started_at: null, finished_at: null }),
      deployment({ id: 'd4', status: 'running', finished_at: null, rollout: rollout({ state: 'waiting', result: null }) }),
    ],
    grants: [mine('shop'), mine('shop-prod'), grant({ fallback_required: true }), grant({ id: 'agr_9', requester: 'u1', status: 'denied', decision_note: 'no ticket' })],
    targets: [target(), target({ id: 't2', name: 'live', environment_tier: 'prod', reachable: false, sync: 'down', last_error: 'dial tcp: timeout' })],
    bindings: [{ id: 'b1', idp_group: 'devs', namespace: null, product: 'shop', user: null, role: 'operator' }],
    audit: [auditEvent(), auditEvent({ id: 2, action: 'deployment.apply', outcome: 'denied', namespace: 'shop' }), auditEvent({ id: 3, outcome: 'failed', details: { reason: 'timeout' } })],
  }
}

const PAGES: [address: string, title: string][] = [
  ['/login', 'Sign in'],
  ['/login?error=wrong_organization', 'Sign in'],
  ['/login?error=invalid_credentials', 'Sign in'],
  ['/', 'Products'],
  ['/p/shop', 'Shop'],
  ['/p/shop/new', 'Add an app'],
  ['/p/shop/a/cart', 'Cart'],
  ['/p/shop/environments', 'Environments of Shop'],
  ['/p/shop/e/prod', 'Shop: prod'],
  ['/p/shop/team', 'Team of Shop'],
  ['/p/unassigned', 'Other apps'],
  ['/p/unassigned/environments', 'Environments of Other apps'],
  ['/n/shop', 'Shop'],
  ['/n/shop/assets/web', 'Web'],
  ['/n/shop/s/web', 'web'],
  ['/n/shop/s/web/revisions/new?from=2', 'New revision'],
  ['/n/shop/s/web/revisions/2', 'Revision 2'],
  ['/deployments/d1', 'Release web to shop'],
  ['/deployments/d2', 'Release web to shop'],
  ['/deployments/d3', 'Release web to shop'],
  ['/deployments/d4', 'Release web to shop'],
  ['/approvals', 'Approvals'],
  ['/access', 'My production access'],
  ['/access/active', 'All production access'],
  ['/access/request', 'Request access'],
  ['/setup', 'Setup'],
  ['/audit', 'Audit'],
  ['/admin/access', 'People'],
  ['/admin/policy', 'Policy'],
  ['/admin/targets', 'Clusters'],
  ['/nope', 'Not found'],
]

/** Opens a page and waits until all of it is there. */
async function open(page: Page, address: string, title?: string) {
  await page.goto(address)
  await expect(page.getByRole('heading', { level: 1, name: title, exact: true })).toBeVisible()
  await expect(page.getByText('Loading…')).toHaveCount(0)
}

/** Everything that the browser complains about, also styles and scripts that the content policy stops (UI-005). */
function complaints(page: Page) {
  const found: string[] = []
  page.on('pageerror', ({ message }) => found.push(message))
  page.on('console', (message) => message.type() === 'error' && found.push(`${page.url()}: ${message.text()}`))
  return found
}

for (const theme of THEMES) {
  test(`UI-033: every page is accessible in the ${theme} theme`, async ({ page }) => {
    const found = complaints(page)
    await choose(page, theme)
    await serve(page, new FakeServer(busy()))
    for (const [address, title] of PAGES) {
      await test.step(address, async () => {
        await open(page, address, title)
        await expectAccessible(page)
      })
    }
    expect(found).toEqual([])
  })
}

test('every page fits a phone', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 700 })
  await serve(page, new FakeServer(busy()))
  for (const [address, title] of PAGES) {
    await test.step(address, async () => {
      await open(page, address, title)
      await expectFits(page)
    })
  }
})

for (const theme of THEMES) {
  test(`SET-006, UI-033: the guide for each sign-in provider is accessible in the ${theme} theme, and fits a phone`, async ({ page }) => {
    await choose(page, theme)
    await serve(page, new FakeServer({ ...busy(), signIn: signInOptions({ provider: null, callback_url: 'https://c8.test/auth/callback' }) }))
    await open(page, '/setup', 'Setup')
    for (const step of [/^1\. /, /^2\. /]) await page.getByRole('button', { name: step }).click()
    const choice = page.getByLabel('Where do people have their account?')
    for (const [name, { place, organization, group }] of Object.entries(PROVIDERS)) {
      await test.step(name, async () => {
        await choice.selectOption(name)
        for (const field of [place, organization]) if (field) await page.getByLabel(field.label).fill(field.example)
        await page.getByLabel('Client ID').fill('control8')
        await page.getByLabel('Group of global admins').fill(group)
        await expect(page.getByRole('region', { name: 'sign-in command' })).toContainText('C8_OIDC_ISSUER')
        await expectAccessible(page)
        await page.setViewportSize({ width: 375, height: 700 })
        await expectFits(page)
        await page.setViewportSize({ width: 1280, height: 720 })
      })
    }
  })
}

const DIALOGS: [address: string, button: string, tab?: string][] = [
  ['/', 'New product'],
  ['/p/shop/a/cart', 'Release to prod'],
  ['/p/shop/a/cart', 'Add environment'],
  ['/p/shop/a/cart', 'GitHub Actions'],
  ['/p/shop/a/cart', 'Change version'],
  ['/p/shop/e/prod', 'Turn on automatic release'],
  ['/p/shop/team', 'Add a person'],
  ['/p/shop/team', 'Change group'],
  ['/n/shop', 'New asset'],
  ['/n/shop', 'New stack'],
  ['/n/shop/s/web', 'Update image of Deployment/api api', 'Settings'],
  ['/n/shop/s/web', 'Teardown', 'Settings'],
  ['/n/shop/s/web/revisions/2', 'Deploy revision 2'],
  ['/deployments/d1', 'Redeploy'],
  ['/deployments/d1', 'Scale'],
  ['/deployments/d3', 'Reject web to shop'],
  ['/admin/access', 'Delete binding devs operator'],
]

for (const theme of THEMES) {
  test(`UI-030, UI-033: every dialog is accessible in the ${theme} theme, and Escape leads back to its button`, async ({ page }) => {
    await choose(page, theme)
    await serve(page, new FakeServer(busy()))
    for (const [address, name, tab] of DIALOGS) {
      await test.step(`${address} ${name}`, async () => {
        await open(page, address)
        if (tab) await page.getByRole('tab', { name: tab }).click()
        const button = page.getByRole('button', { name, exact: true }).first()
        await button.click()
        await expect(page.getByRole('dialog')).toBeVisible()
        await expectAccessible(page)
        await page.keyboard.press('Escape')
        await expect(page.getByRole('dialog')).toBeHidden()
        await expect(button).toBeFocused()
      })
    }
  })
}

for (const theme of THEMES) {
  test(`UI-031, UI-033: messages about a change reach everybody in the ${theme} theme, also while a dialog is open`, async ({ page }) => {
    await choose(page, theme)
    let tries = 0
    await serve(page, new FakeServer(busy(), () => (tries++ ? { status: 204 } : refusal(409, { detail: 'somebody else was faster' }))))
    await open(page, '/admin/access')
    const remove = page.getByRole('button', { name: 'Delete binding devs operator' })
    await remove.click()
    const confirm = page.getByRole('dialog').getByRole('button', { name: 'Delete' })
    await confirm.click()
    await expect(page.getByRole('alert').filter({ hasText: 'somebody else was faster' })).toBeVisible()
    await confirm.click()
    await expect(page.getByRole('status').filter({ hasText: 'Role binding deleted' })).toBeVisible()
    await expectAccessible(page)
  })
}

test('UI-003, UI-020: the stack page follows the event stream, and never runs the name of a workload', async ({ page }) => {
  const evil = '<script>alert(1)</script>'
  const scaled = (ready: number) => stack({ services: [service({ name: evil, ready_replicas: ready })] })
  let asked = false
  page.on('dialog', (dialog) => {
    asked = true
    return dialog.dismiss()
  })
  const send = await serve(page, new FakeServer({ stacks: [scaled(1)] }))
  await page.goto('/n/shop/s/web')
  await expect(page.getByRole('cell', { name: '1/3' })).toBeVisible()
  send('stack.updated', scaled(3), 'shop')
  await expect(page.getByRole('cell', { name: '3/3' })).toBeVisible()
  await expect(page.getByText(evil)).toBeVisible()
  expect(asked).toBe(false)
})
