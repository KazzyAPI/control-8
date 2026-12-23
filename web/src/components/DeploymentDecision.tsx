import Typography from '@mui/material/Typography'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import { can } from '../domain/access'
import { useAct } from '../hooks/useAct'
import { useSession } from '../hooks/useSession'
import { AsyncButton, ConfirmButton, Icon } from './ui'

/** What to read again after somebody decided on a deployment. */
export const refreshDeployment = (id: string) => [['deployment', id], ['current-deployments']]

/** Approves or rejects a release. Whoever may not do that sees who it waits for (AUTH-040). */
export function DeploymentDecision({ deployment }: { deployment: Schemas['Deployment'] }) {
  const me = useSession()
  const act = useAct()
  const { id, stack, namespace, requested_by: requester } = deployment
  if (requester === me.id || !can(me, 'admin', deployment)) {
    return <Typography color="textSecondary">Waiting for {requester === me.id ? 'someone else to approve' : 'an approver'}.</Typography>
  }
  const release = `${stack} to ${namespace}`
  const refresh = refreshDeployment(id)
  return (
    <>
      <AsyncButton
        color="success"
        variant="contained"
        startIcon={<Icon name="approve" />}
        aria-label={`Approve ${release}`}
        onClick={() => act(commands.approveDeployment(id), { done: 'Deployment approved', refresh })}
      >
        Approve
      </AsyncButton>
      <ConfirmButton
        startIcon={<Icon name="close" />}
        aria-label={`Reject ${release}`}
        confirm={{
          title: `Reject ${release}`,
          submit: 'Reject',
          askReason: true,
          onConfirm: (reason) => act(commands.rejectDeployment(id, reason), { done: 'Deployment rejected', refresh }),
        }}
      >
        Reject
      </ConfirmButton>
    </>
  )
}
