import Typography from '@mui/material/Typography'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import { FormDialog, Notice, PhraseInput, ProfileBadge, RadioList, Row, TextInput, TierBadge, Toggle } from '../components/ui'
import { automatic, releaseText } from '../domain/state'
import { deployError } from '../domain/validate'
import { useRelease } from '../hooks/useRelease'

type Picked = 'managed_rollout' | 'as_is'

const PROFILES: { value: Picked; text: string; hint: string }[] = [
  { value: 'managed_rollout', text: 'Managed rollout', hint: 'Rolls out gradually, watches health, and rolls back on its own if it fails.' },
  { value: 'as_is', text: 'As-is', hint: 'Applied exactly as written. No safety net and no automatic rollback.' },
]

const nameOf = (profile: Schemas['SafetyProfile']) => PROFILES.find(({ value }) => value === profile)?.text ?? 'With Parachute'

type DeployRevisionProps = { stack: Schemas['Stack']; revision: Schemas['Revision']; onClose: () => void }

/** Deploys one revision. The person names its safety profile, and types the namespace for production (UI-013, UI-014). */
export function DeployRevisionDialog({ stack, revision, onClose }: DeployRevisionProps) {
  const release = useRelease()
  const [picked, setPicked] = useState<Picked | ''>('')
  const [typed, setTyped] = useState('')
  const [accepted, setAccepted] = useState(false)
  const [reason, setReason] = useState('')
  const { namespace, slug, target, environment_tier: tier, safety_profile: before } = stack
  const { number, safety_profile: profile } = revision
  const prod = tier === 'prod'
  return (
    <FormDialog
      title={`Deploy revision ${number}`}
      icon="deploy"
      tone={prod ? 'error' : 'primary'}
      submit={`Deploy rev ${number} to ${prod ? 'PROD' : 'NON-PROD'} — ${nameOf(profile)}`}
      error={deployError({ picked, typed, accepted }, { profile, tier, namespace })}
      onSubmit={() => release({ stack, revision }, reason.trim())}
      onClose={onClose}
    >
      <Row>
        <TierBadge tier={tier} />
        <ProfileBadge profile={profile} />
        <span>
          to {namespace}/{slug} on {target}
        </span>
      </Row>
      {prod && <Typography>{releaseText(automatic(stack, profile))}</Typography>}
      {stack.state === 'active' && before && before !== profile && (
        <Notice tone="warning" title={`Safety profile changes: ${nameOf(before)} → ${nameOf(profile)}`}>
          The new revision is deployed the new way from now on.
        </Notice>
      )}
      <RadioList label="Confirm the safety profile of this revision" value={picked} options={PROFILES} onChange={setPicked} />
      {profile === 'as_is' && <Toggle box label="I understand there is no automatic rollback" value={accepted} onChange={setAccepted} />}
      {prod && <PhraseInput phrase={namespace} purpose="confirm this production deploy" value={typed} onChange={setTyped} />}
      <TextInput label="Reason (optional)" value={reason} onChange={setReason} />
    </FormDialog>
  )
}
