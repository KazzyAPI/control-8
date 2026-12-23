import Box from '@mui/material/Box'
import Chip, { type ChipProps } from '@mui/material/Chip'
import Tooltip from '@mui/material/Tooltip'
import type { ReactElement } from 'react'
import type { Schemas } from '../../api/client'
import type { Tone } from '../../domain/state'
import { Icon, type IconName } from './Icon'

/** Explains something on hover and on keyboard focus. */
export const Tip = ({ tip, children }: { tip?: string; children: ReactElement }) => (tip ? <Tooltip title={tip}>{children}</Tooltip> : children)

/** MUI places the icon of a chip by its class. */
const Dot = ({ tone, className }: { tone?: Tone; className?: string }) => (
  <Box component="span" aria-hidden className={className} sx={{ width: 8, height: 8, borderRadius: '50%', bgcolor: tone ? `${tone}.main` : 'text.disabled' }} />
)

/** A state in one or two words. The dot and the word say it, so colour is never the only sign (UI-032). */
export const StateBadge = ({ tone, ...props }: { tone?: Tone } & Pick<ChipProps, 'label'>) => (
  <Chip
    icon={<Dot tone={tone} />}
    {...props}
    sx={[
      { '& .MuiChip-icon': { ml: 1, mr: -0.5 } },
      !!tone && ((theme) => ({ bgcolor: theme.vars.palette.Alert[`${tone}StandardBg`], color: theme.vars.palette.Alert[`${tone}Color`] })),
    ]}
  />
)

/** A plain label, such as a role or a namespace. */
export const Tag = (props: Pick<ChipProps, 'label' | 'icon'>) => <Chip variant="outlined" {...props} />

type Status = { tone?: Tone; text?: string; tip?: string }

/** What the API calls a state, in the words of the app page, with a colour and an explanation. */
const STATUS: Record<string, Status> = {
  active: { tone: 'success', tip: 'Currently in effect.' },
  approved: { tone: 'success' },
  blocked: { tone: 'error' },
  degraded: { tone: 'warning', tip: 'Some workloads are not ready.' },
  denied: { tone: 'error', tip: 'An approver said no.' },
  draft: { text: 'not deployed' },
  drifted: { tone: 'warning', tip: 'The cluster differs from the desired revision.' },
  failed: { tone: 'error', tip: 'Finished with an error.' },
  healthy: { tone: 'success', tip: 'All workloads are ready.' },
  held: { tone: 'warning', text: 'held back' },
  locked: { text: 'non-prod only' },
  progressing: { tone: 'info' },
  reachable: { tone: 'success' },
  removed: { tip: 'Taken out of the cluster.' },
  requested: { tone: 'warning', tip: 'Waiting for an approver.' },
  revoked: { tone: 'error', tip: 'Ended early.' },
  starting: { tone: 'info' },
  success: { tone: 'success' },
  synced: { tone: 'success', text: 'up to date' },
  unhealthy: { tone: 'error' },
  unreachable: { tone: 'error' },
  waiting: { tone: 'warning' },
}

/** A state that the API names. */
export function StatusBadge({ status }: { status?: string | null }) {
  const { tone, text, tip } = STATUS[status ?? ''] ?? {}
  return (
    <Tip tip={tip}>
      <StateBadge tone={tone} label={text ?? status ?? 'unknown'} />
    </Tip>
  )
}

type Profile = { text: string; tip?: string; icon?: IconName; color: 'primary' | 'warning' | 'default' }

const PROFILE: Record<Schemas['SafetyProfile'], Profile> = {
  managed_rollout: {
    text: 'Managed rollout',
    tip: 'Control 8 rolls out gradually, watches health and rolls back automatically.',
    icon: 'rollback',
    color: 'primary',
  },
  as_is: {
    text: 'As-is — no safety net',
    tip: 'Applied exactly as written, with no safety net and no automatic rollback.',
    icon: 'warning',
    color: 'warning',
  },
  parachute: { text: 'With Parachute', tip: 'An external rollback agent protects this stack.', icon: 'shield', color: 'default' },
}

const NO_PROFILE: Profile = { text: 'No profile yet', color: 'default' }

/** How a revision is deployed. This is the only way a safety profile is shown (UI-010). */
export function ProfileBadge({ profile }: { profile: Schemas['SafetyProfile'] | null }) {
  const { text, tip, icon, color } = profile ? PROFILE[profile] : NO_PROFILE
  return (
    <Tip tip={tip}>
      <Chip variant="outlined" color={color} icon={icon && <Icon name={icon} />} label={text} />
    </Tip>
  )
}

/** Whether a place is production (UI-015). */
export const TierBadge = ({ tier }: { tier: Schemas['EnvironmentTier'] }) =>
  tier === 'prod' ? (
    <Tip tip="Production: a release needs a grant and an approver, or automatic checks where they are turned on.">
      <Chip color="error" icon={<Icon name="lock" />} label="PROD" sx={{ fontWeight: 700 }} />
    </Tip>
  ) : (
    <Tip tip="Non-production: no access grant needed.">
      <Chip variant="outlined" label="non-prod" />
    </Tip>
  )
