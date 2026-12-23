import Button from '@mui/material/Button'
import { requestAccessPath, type Destination } from '../domain/access'
import { useProdAccess } from '../hooks/useProdAccess'
import { Icon, Notice, TimeLeft } from './ui'

/** Whether the person may change something in production right now, until when, and what to do about it (UI-016, UI-018). */
export function AccessNotice({ to }: { to: Destination }) {
  const { state, grant } = useProdAccess(to)
  if (state === 'open') return null
  if (state === 'bypass') return <Notice tone="warning">Grant bypassed (break-glass)</Notice>
  if (state === 'pending') return <Notice>Awaiting approval</Notice>
  if (grant?.expires_at) {
    return (
      <Notice tone="success" title="Prod access active">
        <TimeLeft label={`Access to ${to.namespace} on ${to.target}`} until={grant.expires_at} minutes={grant.duration_minutes} />
      </Notice>
    )
  }
  return (
    <Notice
      action={
        <Button variant="contained" startIcon={<Icon name="key" />} href={requestAccessPath(to)}>
          Request prod access
        </Button>
      }
    >
      Changes to this prod stack need an access grant.
    </Notice>
  )
}
