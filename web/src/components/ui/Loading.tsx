import Skeleton from '@mui/material/Skeleton'
import Stack from '@mui/material/Stack'
import { Hidden } from './Page'

/** Stands in for content that is on its way. */
export const Loading = ({ lines = 4 }: { lines?: number }) => (
  <Stack role="status" spacing={1}>
    <Hidden>Loading…</Hidden>
    {Array.from({ length: lines }, (_, line) => (
      <Skeleton key={line} variant="rounded" height={line ? 28 : 36} width={line % 3 === 2 ? '65%' : '100%'} />
    ))}
  </Stack>
)
