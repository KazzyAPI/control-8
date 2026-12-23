import LinearProgress from '@mui/material/LinearProgress'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { clock, millisecondsUntil, moment, remaining } from '../../domain/time'
import { useNow } from '../../hooks/useNow'

/** Counts down to the end of something that lasts `minutes`: a clock, a bar, and the same in words (UI-016). */
export function TimeLeft({ label, until, minutes }: { label: string; until: string; minutes: number }) {
  const now = useNow()
  const left = millisecondsUntil(until, now)
  const share = Math.min(100, (left / (minutes * 60_000)) * 100)
  return (
    <Stack spacing={0.5}>
      <Typography>
        Access until {moment(until)} — {remaining(until, now)}{' '}
        <Typography component="span" role="timer" aria-label={label} sx={{ fontWeight: 500, fontVariantNumeric: 'tabular-nums' }}>
          {clock(left)}
        </Typography>
      </Typography>
      <LinearProgress variant="determinate" value={share} color={share < 15 ? 'error' : share < 40 ? 'warning' : 'success'} aria-hidden />
    </Stack>
  )
}
