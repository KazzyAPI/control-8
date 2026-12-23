import Button from '@mui/material/Button'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { ReleaseDialog } from '../dialogs/ReleaseDialog'
import { VersionDialog } from '../dialogs/VersionDialog'
import { can, requestAccessPath, type AccessState } from '../domain/access'
import { imageRefs, mainImage, shortVersion } from '../domain/images'
import { copiesOf, releasesOnChecks, stateOf, versionOf } from '../domain/state'
import { useProdAccess } from '../hooks/useProdAccess'
import { useSession } from '../hooks/useSession'
import { AsIsBadge } from './AppState'
import { DialogButton, Row, SectionCard, StateBadge, TierBadge } from './ui'

type PlaceCardProps = {
  app: Schemas['Asset']
  stack: Schemas['Stack']
  /** The environment, or the namespace of an app outside every product. */
  name: string
  last?: Schemas['Deployment']
  /** Deploys a version of an app that is not in Git, for somebody who may. */
  onDeploy?: () => void
}

const ACCESS_TEXT: Partial<Record<AccessState, string>> = {
  none: 'You need production access to release this.',
  pending: 'Your access request is waiting for approval.',
}

/** One place an app runs in: what runs, why it is not live, and the one button that moves it on (UI-063). */
export function PlaceCard({ app, stack, name, last, onDeploy }: PlaceCardProps) {
  const me = useSession()
  const state = stateOf(stack, last)
  const operates = can(me, 'operator', stack)
  const releases = operates && (state.next === 'release' || state.next === 'retry')
  const access = useProdAccess({ ...stack, automatic: releasesOnChecks(stack) })
  const prepared = stack.git?.revision
  const next = useQuery({ ...queries.revision(stack, prepared ?? 0), enabled: releases && prepared != null }).data
  const coming = mainImage(imageRefs(next?.manifests_input ?? ''), app.image_repo)
  const { ready, desired } = copiesOf(stack)
  return (
    <SectionCard
      title={
        <>
          <Typography variant="h2">{name}</Typography>
          {stack.environment_tier === 'prod' && <TierBadge tier="prod" />}
          <StateBadge tone={state.tone} label={state.label} />
        </>
      }
    >
      <Row>
        <Typography component="code" sx={{ fontSize: '1.25rem', fontWeight: 600, overflowWrap: 'anywhere' }}>
          {versionOf(stack, app.image_repo) ?? '—'}
        </Typography>
        <Typography color="textSecondary">
          {desired ? `${ready} of ${desired} running` : 'Nothing running'}
          {stack.safety_profile === 'managed_rollout' && ', rolls back on its own'}
        </Typography>
        <AsIsBadge stack={stack} />
      </Row>
      {(state.why || coming) && (
        <Typography>
          {coming && <strong>Next: {shortVersion(coming)}. </strong>}
          {state.why}
        </Typography>
      )}
      {releases && ACCESS_TEXT[access.state] && <Typography>{ACCESS_TEXT[access.state]}</Typography>}
      <Row bottom>
        {releases && access.allowed && next && (
          <DialogButton
            variant={state.next === 'release' ? 'contained' : 'outlined'}
            dialog={(close) => <ReleaseDialog stack={stack} revision={next} name={name} onClose={close} />}
          >
            {state.next === 'release' ? `Release to ${name}` : 'Try again'}
          </DialogButton>
        )}
        {releases && access.state === 'none' && (
          <Button variant="contained" href={requestAccessPath(stack)}>
            Request access
          </Button>
        )}
        {state.next === 'look' && last && <Button href={`/deployments/${last.id}`}>{state.label === 'Deploying' ? 'Watch' : 'See why'}</Button>}
        {operates && stack.git && stack.git.status !== 'locked' && stack.environment && (
          <VersionButton app={app} stack={stack} version={stack.git.version} environment={stack.environment} />
        )}
        {onDeploy && (
          <Button variant="contained" onClick={onDeploy}>
            Deploy a version
          </Button>
        )}
        {stack.logs_url && stack.state === 'active' && (
          <Button variant="text" component="a" href={stack.logs_url} target="_blank" rel="noreferrer" aria-label={`Logs of ${name}`}>
            Logs
          </Button>
        )}
        <Button variant="text" href={`/n/${stack.namespace}/s/${stack.slug}`} aria-label={`Details of ${name}`}>
          Details
        </Button>
      </Row>
    </SectionCard>
  )
}

type VersionButtonProps = { app: Schemas['Asset']; stack: Schemas['Stack']; version: string | null; environment: string }

/** Without a version in Git's own words, the YAML has the tag and the file is the place to change it (D-169). */
const VersionButton = ({ app, stack, version, environment }: VersionButtonProps) => (
  <DialogButton
    variant={version === '' ? 'contained' : 'outlined'}
    dialog={(close) => <VersionDialog app={app} stack={stack} environment={environment} onClose={close} />}
  >
    {version === null ? 'Change version' : 'Release a version'}
  </DialogButton>
)
