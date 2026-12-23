import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import { mayRevoke } from '../domain/access'
import { useAct } from '../hooks/useAct'
import { useSession } from '../hooks/useSession'
import { ConfirmButton, Icon } from './ui'

/** Ends access early or takes back a request, for whoever may (GRT-024). */
export function RevokeButton({ grant }: { grant: Schemas['AccessGrant'] }) {
  const act = useAct()
  if (!mayRevoke(useSession(), grant)) return null
  const waiting = grant.status === 'requested'
  const place = `${grant.namespace} on ${grant.target}`
  return (
    <ConfirmButton
      startIcon={<Icon name="close" />}
      aria-label={`${waiting ? 'Cancel' : 'Revoke'} access for ${place}`}
      confirm={{
        title: `${waiting ? 'Cancel the request' : 'Revoke access'} for ${place}`,
        description: waiting
          ? 'The approvers will no longer see this request.'
          : 'Access ends immediately. A rollout already running finishes or rolls back.',
        submit: waiting ? 'Cancel request' : 'Revoke',
        askReason: true,
        onConfirm: (reason) => act(commands.revokeGrant(grant.id, reason), { done: waiting ? 'Request cancelled' : 'Access revoked', refresh: [['grants']] }),
      }}
    >
      {waiting ? 'Cancel' : 'Revoke'}
    </ConfirmButton>
  )
}
