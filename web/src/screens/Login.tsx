import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Paper from '@mui/material/Paper'
import Stack from '@mui/material/Stack'
import TextField from '@mui/material/TextField'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { useSearchParams } from 'react-router'
import * as queries from '../api/queries'
import { ThemeSwitcher } from '../components/ThemeSwitcher'
import { Icon, Loading, Mark, Notice, useTitle } from '../components/ui'

const AGAIN = 'Signing in did not work. Start again from this page.'

/** Why the server sent somebody back to this page after they typed the break-glass password. */
const PASSWORD_ERRORS: Record<string, string> = {
  invalid_credentials: 'That password is not right.',
  rate_limited: 'Too many wrong passwords. Wait 15 minutes and try again.',
  not_found: 'No break-glass password is set on this server.',
}

/** Why it sent them back after they came from the sign-in provider. */
const PROVIDER_ERRORS: Record<string, string> = {
  oidc_off: 'Signing in with a company account is not set up on this server yet.',
  idp_unavailable: 'The sign-in provider could not be reached. Try again in a minute. Global admins see the reason under Setup.',
  idp_refused: 'The sign-in provider refused. Ask whoever runs it whether you may use Control 8.',
  invalid_state: 'That sign-in took too long or began in another browser. Start again from this page.',
  code_exchange_failed: 'The provider did not accept this server. Whoever runs Control 8 should check its client secret, which may have expired.',
  groups_unavailable: 'The provider did not say which groups you are in, so you are not signed in. Whoever runs Control 8 finds the reason in its log.',
  wrong_organization: 'That account does not belong to your company. Sign in with your work account.',
  invalid_id_token: AGAIN,
  internal: AGAIN,
}

/** The text for a reason. The reason is part of the address, so it can be anything. */
const textFor = (texts: Record<string, string>, reason: string) => (Object.hasOwn(texts, reason) ? texts[reason] : undefined)

/** The sign-in page. It offers what this server has (AUTH-009), and everything when the server does not say. */
export function Login() {
  useTitle('Sign in')
  const reason = useSearchParams()[0].get('error') ?? ''
  const { data, isPending } = useQuery(queries.signIn)
  const mistyped = textFor(PASSWORD_ERRORS, reason)
  const error = mistyped ?? textFor(PROVIDER_ERRORS, reason)
  return (
    <Box component="main" sx={{ minHeight: '100dvh', display: 'grid', placeItems: 'center', p: 2 }}>
      <Box sx={{ position: 'absolute', top: 8, right: 8 }}>
        <ThemeSwitcher />
      </Box>
      <Paper sx={{ width: 1, maxWidth: 384, p: 3 }}>
        <Stack spacing={2}>
          <Mark />
          <Typography variant="h1">Sign in</Typography>
          {error && (
            <Notice tone="error" role="alert">
              {error}
            </Notice>
          )}
          {isPending ? (
            <Loading lines={2} />
          ) : (
            <WaysIn provider={data ? data.provider : 'your company account'} password={data?.break_glass ?? true} mistyped={!!mistyped} />
          )}
        </Stack>
      </Paper>
    </Box>
  )
}

/** The company account comes first. The emergency password stays out of the way until somebody asks for it, or is about to try again. */
function WaysIn({ provider, password, mistyped }: { provider: string | null; password: boolean; mistyped: boolean }) {
  const [emergency, setEmergency] = useState(!provider || mistyped)
  if (!provider && !password) {
    return (
      <Notice tone="warning" title="Nobody can sign in yet">
        Whoever installs Control 8 has to set a break-glass password (<code>C8_BREAKGLASS_HASH</code>) or a sign-in provider (<code>C8_OIDC_ISSUER</code>).
      </Notice>
    )
  }
  return (
    <>
      {provider && (
        <Button component="a" href="/auth/login" variant="contained" size="medium" startIcon={<Icon name="key" />}>
          Sign in with {provider}
        </Button>
      )}
      {password && (emergency ? <PasswordForm /> : <Button onClick={() => setEmergency(true)}>Use the break-glass password</Button>)}
    </>
  )
}

/** A plain post to the server, which answers with a redirect. */
function PasswordForm() {
  const [busy, setBusy] = useState(false)
  return (
    <Stack component="form" spacing={1.5} method="post" action="/auth/break-glass" onSubmit={() => setBusy(true)}>
      <TextField
        label="Break-glass password"
        type="password"
        name="password"
        autoComplete="current-password"
        helperText="For emergencies and the first setup; every use is audited. There is no default: whoever installed Control 8 chose it."
        slotProps={{ inputLabel: { shrink: true, required: false }, htmlInput: { required: true } }}
      />
      <Button type="submit" loading={busy}>
        Sign in
      </Button>
    </Stack>
  )
}
