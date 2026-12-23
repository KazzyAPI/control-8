import { expect, it } from 'vitest'
import { deployment, rollout, workload } from '../test/fixtures'
import { reasonOf, stepsOf } from './progress'

const steps = (part: Parameters<typeof deployment>[0]) => stepsOf(deployment(part), { image: 'r/api:1', config: 'Differs from revision 1.' })
const states = (part: Parameters<typeof deployment>[0]) => steps(part).map(({ label, state }) => `${label} ${state}`)

it('D-157: every step before the current one is done', () => {
  expect(states({ status: 'pending_approval', rollout: null })).toEqual(['Check config todo', 'Apply todo', 'Pull image todo', 'Health todo', 'Done todo'])
  expect(states({ status: 'queued', rollout: null })[0]).toBe('Check config current')
  expect(states({ status: 'running', rollout: rollout({ state: 'pending', result: null }) })[1]).toBe('Apply current')
  expect(states({ status: 'running', rollout: rollout({ state: 'waiting', result: null }) })).toEqual([
    'Check config done',
    'Apply done',
    'Pull image done',
    'Health current',
    'Done todo',
  ])
  expect(states({}).every((state) => state.endsWith('done'))).toBe(true)
})

it('an image that cannot be pulled stops at that step and says why', () => {
  const waiting = rollout({ state: 'waiting', result: null, workloads: [workload({ reason: 'ErrImagePull: repo not found' })] })
  const pull = steps({ status: 'running', rollout: waiting })[2]
  expect(pull).toEqual({ label: 'Pull image', detail: 'ErrImagePull: repo not found', state: 'current' })
})

it('a release that was refused before it wrote anything never claims that something was applied', () => {
  const refused = steps({ status: 'failed', error: 'policy_denied: no', rollout: null })
  expect(refused.map(({ label, state }) => `${label} ${state}`)).toEqual(['Check config done', 'Apply failed', 'Done todo'])
  expect(refused[1].detail).toBe('Nothing that runs was changed.')
  const halfway = steps({ status: 'failed', error: 'apply_failed: conflict', rollout: rollout({ state: 'pending', result: null }) })
  expect(halfway[1]).toEqual({ label: 'Apply', detail: 'Not everything was applied.', state: 'failed' })
})

it('D-171: taking over a running app is no rollout, and a removal has one step', () => {
  expect(steps({ rollout: null })[1].detail).toMatch(/^Took over/)
  expect(states({ action: 'teardown', status: 'running', rollout: null })).toEqual(['Remove current'])
  expect(states({ action: 'teardown', rollout: null })).toEqual(['Remove done'])
})

it('an error splits into its code and its sentence', () => {
  expect(reasonOf('policy_denied: no: really')).toEqual({ code: 'policy_denied', text: 'no: really' })
  expect(reasonOf('plain text')).toEqual({ code: undefined, text: 'plain text' })
})
