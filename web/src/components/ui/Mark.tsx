import Box from '@mui/material/Box'

/** The name is the mark: the word, and the number as its only accent. */
export function Mark({ plain }: { plain?: boolean }) {
  return (
    <Box component="span" sx={{ fontSize: '1.125rem', fontWeight: 600, letterSpacing: '-0.02em', whiteSpace: 'nowrap' }}>
      Control{' '}
      <Box component="span" sx={{ color: plain ? 'inherit' : 'primary.main' }}>
        8
      </Box>
    </Box>
  )
}
