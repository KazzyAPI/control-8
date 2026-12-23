import Typography from '@mui/material/Typography'
import type { Schemas } from '../api/client'
import { stateOf, versionOf } from '../domain/state'
import { useNewest } from '../hooks/useNewest'
import { Row, StateBadge } from './ui'

type Stack = Schemas['Stack']

/** Marks what runs without a safety net. A managed rollout is the default and needs no mark (D-164). */
export const AsIsBadge = ({ stack }: { stack: Stack }) =>
  stack.safety_profile === 'as_is' ? <StateBadge tone="warning" label="No automatic rollback" /> : null

/** Which version of an app runs somewhere, and how it is doing. */
export function AppState({ stack, image }: { stack: Stack; image: string | null }) {
  const { tone, label } = stateOf(stack, useNewest()(stack))
  return (
    <Row>
      <Typography component="code">{versionOf(stack, image) ?? '—'}</Typography>
      <StateBadge tone={tone} label={label} />
      <AsIsBadge stack={stack} />
    </Row>
  )
}
