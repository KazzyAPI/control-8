import { screen, waitFor, within } from '@testing-library/react'
import { expect, it } from 'vitest'
import { deployment, failedScan, MANIFEST, member, revision, rollout, stack, workload } from '../test/fixtures'
import type { World } from '../test/server'
import { button, fill, press, visit } from '../test/visit'

const steps = () => within(screen.getByRole('list', { name: 'Deploy steps' }))

it('D-157, UI-018: a deployment shows its progress and then its result, live', async () => {
  const running = deployment({
    status: 'running',
    safety_profile: 'as_is',
    grant_bypass: 'break_glass',
    finished_at: null,
    rollout: rollout({ state: 'waiting', result: null, workloads: [workload({ updated: 1, ready: 1 })] }),
  })
  const server = await visit('/deployments/d1', { deployments: [running] })
  expect(await screen.findByText('Deploying')).toBeTruthy()
  expect(steps().getByText('Pull image')).toBeTruthy()
  expect(screen.getByText('1/3', { selector: 'td:nth-of-type(1)' })).toBeTruthy()
  expect(screen.getByText(/grant bypassed/)).toBeTruthy()
  server.emit('deployment.updated', { ...running, status: 'succeeded', rollout: rollout() }, 'shop')
  expect(await screen.findByText('Released')).toBeTruthy()
  expect(steps().getByText(/Rollout result: healthy/)).toBeTruthy()
})

it('a failure says why in words, and a rollback says where it went', async () => {
  const failed = deployment({ status: 'failed', error: 'rollout_failed: api did not become ready', rollout: rollout({ result: 'rolled_back', rolled_back_to: 2 }) })
  await visit('/deployments/d1', { deployments: [{ ...failed, output: 'line 1' }] })
  const alert = await screen.findByRole('alert')
  expect(alert.textContent).toBe('Deployment failedapi did not become ready rollout_failed')
  expect(screen.getByText('The rollout went back to revision 2.')).toBeTruthy()
  expect(await screen.findByText('line 1')).toBeTruthy()
})

it('REL-001, REL-004: the checks that replace a grant are listed with what they found', async () => {
  await visit('/deployments/d1', { deployments: [deployment({ status: 'failed', release_mode: 'automatic', checks: [failedScan], rollout: null })] })
  expect(await screen.findByText('Vulnerabilities: blocked.')).toBeTruthy()
  expect(screen.getByText(/1 critical/)).toBeTruthy()
  expect(screen.getByText(/These replace the grant and the approver/)).toBeTruthy()
})

const FINISHED: Partial<World> = {
  stacks: [stack({ environment_tier: 'non-prod' })],
  revisions: [{ ...revision({ number: 2, manifests_input: MANIFEST, database_services: ['Deployment/db'] }), namespace: 'shop', stack: 'web' }],
  deployments: [deployment({ revision: 2, environment_tier: 'non-prod' })],
  diff: '-image: r/api:0\n+image: r/api:1\n',
}

it('D-157: a finished deployment shows what changed, and can run again with another number of copies', async () => {
  const scaled = revision({ number: 3 })
  const server = await visit('/deployments/d1', FINISHED, ({ path }, world) => {
    if (path.endsWith('/revisions')) return { status: 201, body: scaled }
    world.deployments = [...world.deployments, deployment({ id: 'd2', revision: 3, status: 'running' })]
    return { status: 202, body: world.deployments[1] }
  })
  expect(await screen.findByText('Revision 1 to 2')).toBeTruthy()
  expect(steps().getByText('Differs from revision 1.')).toBeTruthy()
  expect(await screen.findByRole('button', { name: 'Redeploy' })).toBeTruthy()
  await press('Scale')
  await press('Scale to 2')
  expect(await screen.findByText('It has 2 already')).toBeTruthy()
  fill('Replicas', '4')
  await press('Scale to 4')
  await waitFor(() => expect(server.sent.map(({ path }) => path.split('/').at(-1))).toEqual(['revisions', 'deployments']))
  expect(server.sent[0].body).toEqual({
    safety_profile: 'managed_rollout',
    manifests: MANIFEST.replace('replicas: 2', 'replicas: 4'),
    base_revision: 2,
    database_services: ['Deployment/db'],
  })
  expect(server.sent[1].body).toMatchObject({ revision: 3 })
})

const waiting = deployment({ status: 'pending_approval', requested_by: 'u2', requested_by_name: 'Bo', rollout: null, started_at: null, finished_at: null })

it('AUTH-040: somebody else approves a release, and it is read again', async () => {
  const server = await visit('/deployments/d1', { deployments: [waiting] }, (_, world) => {
    world.deployments = [{ ...waiting, status: 'queued', approved_by: 'u1', approved_by_name: 'Ann' }]
    return { status: 200, body: world.deployments[0] }
  })
  await screen.findByText('Needs approval')
  expect(screen.queryByRole('progressbar')).toBeNull()
  await press('Approve web to shop')
  expect(await screen.findByText(/approved by Ann/)).toBeTruthy()
  expect(server.sent[0]).toMatchObject({ method: 'POST', path: '/deployments/d1/approve' })
})

it('AUTH-040: nobody approves their own release, but they can cancel it', async () => {
  await visit('/deployments/d1', { deployments: [{ ...waiting, requested_by: 'u1' }] })
  expect(await screen.findByText('Waiting for someone else to approve.')).toBeTruthy()
  expect(screen.queryByRole('button', { name: /Approve/ })).toBeNull()
  expect(button('Cancel deployment')).toBeTruthy()
})

it('a viewer sees who a release waits for, and no buttons', async () => {
  await visit('/deployments/d1', { me: member('viewer'), deployments: [{ ...waiting, product: 'shop' }] })
  expect(await screen.findByText('Waiting for an approver.')).toBeTruthy()
  expect(within(screen.getByRole('main')).queryByRole('button')).toBeNull()
})
