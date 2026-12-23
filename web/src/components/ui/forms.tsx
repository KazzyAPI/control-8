import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import type { ReactNode } from 'react'
import { useSubmit } from '../../hooks/useSubmit'
import { TextInput } from './inputs'
import { FormError } from './Notice'

type FormProps = {
  label: string
  submit: string
  /** Why the form cannot be sent yet. It shows once somebody tries. */
  error: string | null
  onSubmit: () => Promise<unknown>
  /** Puts the button next to the only field. */
  inline?: boolean
  children: ReactNode
}

/** A form inside a page. */
export function Form({ label, submit, error, onSubmit, inline, children }: FormProps) {
  const form = useSubmit(error, onSubmit)
  return (
    <Stack component="form" aria-label={label} noValidate onSubmit={form.submit} direction={inline ? 'row' : 'column'} spacing={inline ? 1 : 2} sx={{ alignItems: inline ? 'flex-start' : 'stretch' }}>
      {children}
      <FormError text={form.error} />
      <Button type="submit" variant="contained" loading={form.busy} sx={{ alignSelf: 'flex-start', height: inline ? 37 : undefined }}>
        {submit}
      </Button>
    </Stack>
  )
}

/** Why a typed confirmation does not count yet. */
export const phraseError = (typed: string, phrase?: string) => (!phrase || typed === phrase ? null : `Type "${phrase}" to confirm`)

type PhraseProps = { phrase: string; purpose?: string; value: string; onChange: (value: string) => void }

/** Asks to type a name, so that nobody changes production by habit. */
export const PhraseInput = ({ phrase, purpose = 'confirm', ...field }: PhraseProps) => (
  <TextInput label={`Type ${phrase} to ${purpose}`} {...field} />
)
