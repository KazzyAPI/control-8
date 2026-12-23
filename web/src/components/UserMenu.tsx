import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Popover from '@mui/material/Popover'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import { approves } from '../domain/access'
import { clearDrafts } from '../domain/draft'
import { useSession } from '../hooks/useSession'
import { AsyncButton, Hidden, Initials, Row, Tag } from './ui'

const METHODS: Record<Schemas['Principal']['auth_method'], string> = { oidc: 'your company account', break_glass: 'password', token: 'a token' }

/** Ends the session. The sign-in page needs a new page load, whatever the answer was. */
async function signOut(csrf: string | null) {
  clearDrafts()
  try {
    await fetch('/auth/logout', { method: 'POST', credentials: 'same-origin', headers: { 'X-CSRF-Token': csrf ?? '' } })
  } finally {
    window.location.assign('/login')
  }
}

/** Who is signed in, what they are, and the way out. */
export function UserMenu() {
  const me = useSession()
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const tags = [
    ...(me.auth_method === 'break_glass' ? ['Break-glass'] : []),
    ...(me.global_admin ? ['Global admin'] : []),
    ...(approves(me) ? ['Approver'] : []),
  ]
  return (
    <>
      <Button
        variant="text"
        color="inherit"
        aria-haspopup="dialog"
        startIcon={<Initials name={me.display_name} small />}
        onClick={(event) => setAnchor(event.currentTarget)}
        sx={{ minWidth: 0, '& .MuiButton-startIcon': { mr: { xs: -0.5, md: 1 } } }}
      >
        <Hidden below="md">{me.display_name}</Hidden>
      </Button>
      <Popover
        open={!!anchor}
        anchorEl={anchor}
        onClose={() => setAnchor(null)}
        anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
        transformOrigin={{ vertical: 'top', horizontal: 'right' }}
        slotProps={{ paper: { role: 'dialog', 'aria-label': 'You', sx: { width: 288, p: 2 } } }}
      >
        <Stack spacing={1.5}>
          <Stack direction="row" spacing={1.5} sx={{ alignItems: 'center' }}>
            <Initials name={me.display_name} />
            <Box sx={{ minWidth: 0, overflowWrap: 'anywhere' }}>
              <Typography sx={{ fontWeight: 500 }}>{me.display_name}</Typography>
              <Typography color="textSecondary">Signed in with {METHODS[me.auth_method]}</Typography>
            </Box>
          </Stack>
          {tags.length > 0 && (
            <Row>
              {tags.map((tag) => (
                <Tag key={tag} label={tag} />
              ))}
            </Row>
          )}
          <AsyncButton onClick={() => signOut(me.csrf_token)}>Sign out</AsyncButton>
          <Typography variant="caption" color="textSecondary">
            Control 8 {__C8_VERSION__}
          </Typography>
        </Stack>
      </Popover>
    </>
  )
}
