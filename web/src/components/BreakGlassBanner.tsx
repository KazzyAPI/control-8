import Button from '@mui/material/Button'
import { millisecondsUntil, moment } from '../domain/time'
import { useNow } from '../hooks/useNow'
import { useSession } from '../hooks/useSession'
import { Notice } from './ui'

/** Tells every global admin that somebody uses the emergency sign-in, for as long as it is open (AUTH-014). */
export function BreakGlassBanner() {
  const { auth_method, break_glass_until } = useSession()
  const now = useNow()
  if (auth_method === 'break_glass' || !millisecondsUntil(break_glass_until, now)) return null
  return (
    <Notice tone="error" action={<Button color="inherit" href="/audit">Audit log</Button>}>
      A break-glass session is open, until {moment(break_glass_until)} at the latest. It can change everything, production included.
    </Notice>
  )
}
