import { expect, it } from 'vitest'
import type { Schemas } from '../api/client'
import { deployment, git, service, stack } from '../test/fixtures'
import { copiesOf, newestFirst, readyOf, requesterOf, resultOf, stateOf, statusOf, summaryOf, versionOf, type Tone } from './state'

type Stack = Partial<Schemas['Stack']>

it.each<[why: string, label: string, stack: Stack, last?: Partial<Schemas['Deployment']>]>([
  ['it runs', 'Live', {}],
  ['a deployment runs', 'Deploying', { environment_tier: 'non-prod' }, { status: 'running' }],
  ['Git prepared a release that a person starts', 'Ready to release', { git: git({ status: 'waiting' }) }],
  ['the checks start the release', 'Waiting', { git: git({ status: 'waiting' }), release_mode: 'automatic' }],
  ['as-is never releases on checks', 'Ready to release', { git: git({ status: 'waiting' }), release_mode: 'automatic', safety_profile: 'as_is' }],
  ['a second person is asked', 'Needs approval', { git: git({ status: 'waiting' }) }, { status: 'pending_approval' }],
  ['a check refused it', 'Blocked', { git: git({ status: 'blocked' }) }],
  ['a rollback failed', 'Stopped', { rollout_frozen: true, git: git() }],
  ['an older failure of an app that runs what Git says', 'Live', { git: git() }, { status: 'failed' }],
  ['the status of Git is one read behind', 'Live', { git: git({ status: 'waiting', revision: 4 }), environment_tier: 'non-prod' }, { revision: 4 }],
  ['the version before still runs', 'Update failed', {}, { status: 'failed' }],
  ['nothing runs any more', 'Failed', { health: 'degraded' }, { status: 'failed' }],
  ['copies are missing', 'Unhealthy', { health: 'degraded' }],
  ['the YAML keeps it out of production', 'Non-prod only', { git: git({ status: 'locked' }) }],
  ['no version was named yet', 'No version yet', { git: git({ version: '' }) }],
  ['it was never deployed', 'Not deployed', { state: 'draft', health: 'unknown' }],
  ['the cluster does not answer', 'Unknown', { health: 'unknown' }],
])('UI-061: %s: %s', (_, label, part, last) => {
  expect(stateOf(stack(part), last && deployment(last)).label).toBe(label)
})

it('UI-061: a product is as good as its worst app', () => {
  const summary = (...tones: Tone[]) => summaryOf(tones.map((tone) => ({ tone, label: '' })), 0).text
  expect(summary('success', 'warning', 'info')).toBe('1 is waiting for someone')
  expect(summary('error', 'error', 'warning')).toBe('2 need a fix')
  expect(summary('success', 'info')).toBe('Deploying')
  expect(summary('success')).toBe('All live')
  expect(summary()).toBe('Nothing running')
  expect(summaryOf([{ tone: 'warning', label: '' }], 1).text).toBe('1 needs a fix')
})

it('a stack says its version and its copies', () => {
  const two = stack({ services: [service({ image_ref: 'r/side:9', desired_replicas: 1, ready_replicas: 0 }), service({ image_ref: 'r/api:1.4@sha256:abc' })] })
  expect(versionOf(two, 'r/api')).toBe('1.4')
  expect(versionOf(stack({ services: [] }))).toBeNull()
  expect(copiesOf(two)).toEqual({ ready: 3, desired: 4 })
  expect(readyOf(two)).toBe('3/4')
  expect([statusOf(two), statusOf(stack({ state: 'removed' }))]).toEqual(['healthy', 'removed'])
})

it('a deployment says who asked and how it went', () => {
  expect(requesterOf(deployment({ requested_by: 'git' }))).toBe('Merge')
  expect(requesterOf(deployment({ requested_by: 'github:acme/cart' }))).toBe('Pipeline acme/cart')
  expect(requesterOf(deployment())).toBe('Ann')
  expect(resultOf({ status: 'cancelled' })).toEqual({ tone: 'warning', text: 'Cancelled' })
})

it('deployments sort by when they ended, and those still to start come first', () => {
  const ids = [
    deployment({ id: 'old', finished_at: '2026-01-01T00:00:00Z' }),
    deployment({ id: 'waiting', started_at: null, finished_at: null }),
    deployment({ id: 'new', finished_at: '2026-02-01T00:00:00Z' }),
  ]
    .sort(newestFirst)
    .map(({ id }) => id)
  expect(ids).toEqual(['waiting', 'new', 'old'])
})
