import type { Schemas } from '../api/client'

type Deployment = Pick<Schemas['Deployment'], 'action' | 'status' | 'error' | 'rollout'>

/** One step of a deployment, what it found, and how it went. */
export type DeployStep = { label: string; detail: string; state: 'done' | 'current' | 'failed' | 'todo' }

const ENDED: Deployment['status'][] = ['failed', 'rejected', 'cancelled']

/** Splits `code: sentence`, the way the server writes an error. The code is for support and scripts. */
export function reasonOf(error: string) {
  const [, code, text] = /^([a-z_]+): (.*)$/s.exec(error) ?? []
  return { code, text: text ?? error }
}

const sentence = ({ error, status }: Deployment) => (error ? reasonOf(error).text : status)

/** Gives each step its state: the steps before `at` are done, and the one there is running or is where it failed. */
const place = (steps: Omit<DeployStep, 'state'>[], at: number, failed: boolean): DeployStep[] =>
  steps.map((step, index) => ({ ...step, state: index < at ? 'done' : index > at ? 'todo' : failed ? 'failed' : 'current' }))

/**
 * What a deployment went through, one step after the other (D-157). Every apply records a rollout. One that ended without it wrote
 * nothing: it was refused before the start, or it took over what runs already (D-171).
 */
export function stepsOf(deployment: Deployment, { image, config }: { image?: string; config: string }): DeployStep[] {
  const { action, status, rollout } = deployment
  const done = status === 'succeeded'
  const failed = ENDED.includes(status)
  const check = { label: 'Check config', detail: config }
  if (action === 'teardown') {
    const detail = done ? 'Everything but stored data is removed.' : failed ? sentence(deployment) : 'Removing.'
    return place([{ label: 'Remove', detail }], done ? 1 : 0, failed)
  }
  if (!rollout && (done || failed)) {
    const steps = [
      check,
      { label: 'Apply', detail: done ? 'Took over what already runs, without changing it.' : 'Nothing that runs was changed.' },
      { label: 'Done', detail: done ? 'Control 8 manages it from now on.' : 'What ran before still runs.' },
    ]
    return place(steps, done ? steps.length : 1, failed)
  }

  const reasons = rollout?.workloads.flatMap(({ reason }) => reason || []) ?? []
  const pull = reasons.find((reason) => /pull/i.test(reason))
  const applied = done || (!!rollout && rollout.state !== 'pending')
  const health = rollout?.result
    ? `Rollout result: ${rollout.result.replace('_', ' ')}.`
    : (reasons.at(0) ?? (applied && failed ? 'Did not become healthy.' : 'Waits for the copies to be ready.'))
  const steps = [
    check,
    { label: 'Apply', detail: applied ? 'Manifests applied.' : failed ? 'Not everything was applied.' : 'Writes the manifests to the cluster.' },
    { label: 'Pull image', detail: pull ?? image ?? 'No image in this revision.' },
    { label: 'Health', detail: health },
    { label: 'Done', detail: done ? 'Deployed.' : failed ? sentence(deployment) : 'Not finished.' },
  ]
  if (done) return place(steps, steps.length, false)
  if (status === 'pending_approval') return place(steps, -1, false)
  if (status === 'queued') return place(steps, 0, false)
  return place(steps, applied ? (pull ? 2 : 3) : 1, failed)
}
