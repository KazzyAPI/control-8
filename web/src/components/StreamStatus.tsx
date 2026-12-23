import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Dialog from '@mui/material/Dialog'
import DialogActions from '@mui/material/DialogActions'
import DialogContent from '@mui/material/DialogContent'
import DialogTitle from '@mui/material/DialogTitle'
import { indicator, staleness, type Connection } from '../events/connection'
import type { Tone } from '../domain/state'
import { moment } from '../domain/time'
import { useNow } from '../hooks/useNow'
import { Notice, StateBadge, Tip } from './ui'

const LOOK: Record<ReturnType<typeof indicator>, { tone: Tone; tip: string }> = {
  Connected: { tone: 'success', tip: 'Changes appear as they happen.' },
  'Reconnecting…': { tone: 'warning', tip: 'Connection lost: retrying, data may be stale.' },
  Offline: { tone: 'error', tip: 'Offline for over 30 s: data is stale until the stream returns.' },
}

/** Whether what is on the screen is up to date, in a word (UI-022). */
export function ConnectionIndicator({ connection }: { connection: Connection }) {
  const word = indicator(connection, useNow())
  const { tone, tip } = LOOK[word]
  return (
    <Tip tip={tip}>
      <StateBadge tone={tone} label={word} />
    </Tip>
  )
}

/** Says that the data is getting old, and since when (UI-023). */
export function StaleBanner({ connection, onRetry }: { connection: Connection; onRetry: () => void }) {
  const level = staleness(connection, useNow())
  if (level === 'none') return null
  const last = moment(new Date(connection.lastLive ?? connection.since).toISOString())
  return (
    <Notice tone={level === 'red' ? 'error' : 'warning'} action={level === 'red' && <Button onClick={onRetry}>Retry now</Button>}>
      Live updates paused — showing data from {last}. Reconnecting…
    </Notice>
  )
}

/** The session is over: nothing on the screen works any more (UI-025). The sign-in page needs a new page load. */
export const SessionEnded = () => (
  <Dialog open role="alertdialog" maxWidth="xs" aria-labelledby="session-ended">
    <DialogTitle id="session-ended">Your session ended</DialogTitle>
    <DialogContent>
      <Box>Sign in again to keep working.</Box>
    </DialogContent>
    <DialogActions>
      <Button component="a" href="/login" variant="contained" autoFocus>
        Log in
      </Button>
    </DialogActions>
  </Dialog>
)
