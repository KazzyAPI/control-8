import type { Schemas } from '../api/client'

/** What people call a product. The built-in one holds the apps that belong to no other. */
export const productName = ({ builtin, name }: Pick<Schemas['Product'], 'builtin' | 'name'>) => (builtin ? 'Other apps' : name)

/** The environments of a product as choices. */
export const environmentOptions = (environments: Pick<Schemas['Environment'], 'name' | 'effective_tier'>[]) =>
  environments.map(({ name, effective_tier: tier }) => ({ value: name, text: tier === 'prod' ? `${name} (production)` : name }))

const PROFILE_TAGS: Record<Schemas['SafetyProfile'], string> = { managed_rollout: '[ROLLOUT]', as_is: '[AS-IS]', parachute: '[PARACHUTE]' }

/** The text of the browser tab of a stack: production and the safety profile show without opening it (UI-012). */
export function stackTab({ slug, namespace, environment_tier: tier, safety_profile: profile }: Schemas['Stack']) {
  return [slug, '—', namespace, tier === 'prod' ? '[PROD]' : '[NON-PROD]', profile && PROFILE_TAGS[profile]].filter(Boolean).join(' ')
}

const ORIGINS: Record<Schemas['Revision']['origin'], string> = { user: 'Written here', image_update: 'New version', git: 'Git', adoption: 'Taken over' }

/** Where a revision came from. */
export const originOf = ({ origin, git_commit: commit }: Pick<Schemas['Revision'], 'origin' | 'git_commit'>) =>
  commit ? `${ORIGINS[origin]} ${commit.slice(0, 7)}` : ORIGINS[origin]
