import type { Schemas } from '../api/client'
import { mainImage, shortVersion } from './images'

type Stack = Schemas['Stack']
type Deployment = Schemas['Deployment']

/** How good or bad something is. Never shown as colour alone (UI-032). */
export type Tone = 'success' | 'warning' | 'error' | 'info'

/** How an app is doing in one environment: a word, the reason, and what the person can do about it. */
export type State = { tone?: Tone; label: string; why?: string | null; next?: 'release' | 'retry' | 'look' }

const HEALTH: Partial<Record<Stack['health'], State>> = {
  healthy: { tone: 'success', label: 'Live' },
  progressing: { tone: 'info', label: 'Starting' },
  degraded: { tone: 'error', label: 'Unhealthy', why: 'Not every copy is running.', next: 'look' },
  drifted: { tone: 'warning', label: 'Changed outside', why: 'Someone changed the cluster directly. The next release puts it back.' },
}

/** Whether a release runs as soon as every check passes (D-158). An as-is revision cannot roll back, so it always waits for people. */
export const automatic = (at: Pick<Stack, 'release_mode'>, profile: Schemas['SafetyProfile'] | null) =>
  at.release_mode === 'automatic' && profile === 'managed_rollout'

/** The same for the revision that a stack runs. A stack that never ran anything counts as a managed rollout. */
export const releasesOnChecks = (stack: Pick<Stack, 'release_mode' | 'safety_profile'>) =>
  automatic(stack, stack.safety_profile ?? 'managed_rollout')

/** What Git has to say about an app, or undefined when it says nothing that matters more than the health of the app. */
function gitState(stack: Stack, git: Schemas['GitState'], last?: Deployment): State | undefined {
  if (git.status === 'locked') return { label: 'Non-prod only', why: git.message }
  if (git.version === '') return { label: 'No version yet', why: 'Release one here, or from a pipeline.' }
  if (git.status === 'blocked') return { tone: 'error', label: 'Blocked', why: `${git.message ?? ''} Merge a fix and it releases on its own.`.trim(), next: 'retry' }
  if (git.status === 'failed') {
    const why = git.version ? `Version ${git.version.slice(0, 12)} did not start. Release another one.` : 'The last version did not start. Merge a fix.'
    return { tone: 'error', label: failed(stack), why, next: 'look' }
  }
  if (git.status === 'held') return { tone: 'warning', label: 'Held back', why: git.message }
  const released = last?.status === 'succeeded' && last.revision === git.revision
  if (git.status !== 'waiting' || released) return undefined
  if (stack.environment_tier === 'prod' && !releasesOnChecks(stack)) return { tone: 'warning', label: 'Ready to release', next: 'release' }
  return { tone: 'info', label: 'Waiting', why: git.message }
}

/** The version next to the word is the one that still runs. */
const failed = (stack: Stack) => (stack.health === 'healthy' ? 'Update failed' : 'Failed')

/** The one place that turns deployments, Git, health and rollout into a word and a next step (D-164). */
export function stateOf(stack: Stack, last?: Deployment): State {
  if (last?.status === 'pending_approval') return { tone: 'warning', label: 'Needs approval', why: 'Someone else has to approve this release.', next: 'look' }
  if (last?.status === 'running' || last?.status === 'queued') return { tone: 'info', label: 'Deploying', next: 'look' }
  if (stack.rollout_frozen) return { tone: 'error', label: 'Stopped', why: 'A rollback failed. An admin must deploy a version.', next: 'look' }
  const git = stack.git && gitState(stack, stack.git, last)
  if (git) return git
  if (!stack.git && last?.status === 'failed') return { tone: 'error', label: failed(stack), why: 'The last version did not start.', next: 'look' }
  if (stack.state !== 'active') return { label: 'Not deployed' }
  return HEALTH[stack.health] ?? { label: 'Unknown' }
}

/** The version a stack runs, or null when it runs nothing. */
export function versionOf(stack: Stack, image?: string | null) {
  const ref = mainImage(stack.services.flatMap((service) => service.image_ref ?? []), image)
  return ref ? shortVersion(ref) : null
}

/** How many copies of a stack are ready, and how many there should be. */
export const copiesOf = (stack: Stack) => ({
  ready: stack.services.reduce((sum, service) => sum + service.ready_replicas, 0),
  desired: stack.services.reduce((sum, service) => sum + service.desired_replicas, 0),
})

/** The state of a stack in the words of the API: its health once it runs. */
export const statusOf = ({ state, health }: Pick<Stack, 'state' | 'health'>) => (state === 'active' ? health : state)

/** Ready copies out of the wanted ones, the way kubectl writes it. */
export function readyOf(stack: Stack) {
  const { ready, desired } = copiesOf(stack)
  return `${ready}/${desired}`
}

const counted = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`

/** The worst state among the apps of a product, for its card. `broken` counts apps whose YAML has a problem. */
export function summaryOf(states: State[], broken: number): { tone?: Tone; text: string } {
  const count = (tone: Tone) => states.filter((state) => state.tone === tone).length
  const errors = count('error') + broken
  if (errors) return { tone: 'error', text: counted(errors, 'needs a fix', 'need a fix') }
  if (count('warning')) return { tone: 'warning', text: counted(count('warning'), 'is waiting for someone', 'are waiting for someone') }
  if (count('info')) return { tone: 'info', text: 'Deploying' }
  return count('success') ? { tone: 'success', text: 'All live' } : { text: 'Nothing running' }
}

const RESULTS: Record<Deployment['status'], [Tone, string]> = {
  succeeded: ['success', 'Released'],
  failed: ['error', 'Failed'],
  rejected: ['error', 'Rejected'],
  cancelled: ['warning', 'Cancelled'],
  pending_approval: ['warning', 'Needs approval'],
  queued: ['info', 'Deploying'],
  running: ['info', 'Deploying'],
}

/** How a deployment went. */
export function resultOf({ status }: Pick<Deployment, 'status'>) {
  const [tone, text] = RESULTS[status]
  return { tone, text }
}

/** Who asked for a deployment: a person, a merge or a pipeline. */
export function requesterOf({ requested_by: by, requested_by_name: name }: Pick<Deployment, 'requested_by' | 'requested_by_name'>) {
  if (by === 'git') return 'Merge'
  return by.startsWith('github:') ? `Pipeline ${by.slice('github:'.length)}` : (name ?? by)
}

/** When a deployment ended, or began while it still runs. One that has not begun yet counts as the newest. */
export const momentOf = (deployment: Deployment) => deployment.finished_at ?? deployment.started_at

/** Newest first; what has not begun yet comes before everything else. */
export const newestFirst = (a: Deployment, b: Deployment) => (momentOf(b) ?? '9').localeCompare(momentOf(a) ?? '9')

/** What stands between a production release and the cluster, in one sentence. */
export const releaseText = (onChecks: boolean) =>
  onChecks
    ? 'Runs as soon as the policy, image and rollback checks pass. No grant and no approver needed.'
    : 'Someone else has to approve this before it runs. You cannot approve your own.'
