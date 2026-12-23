import Button, { type ButtonProps } from '@mui/material/Button'
import Link from '@mui/material/Link'
import { useState, type ReactNode } from 'react'
import { Icon } from './Icon'

/** A button that is busy until what it started has finished. */
export function AsyncButton({ onClick, ...props }: Omit<ButtonProps, 'onClick' | 'loading'> & { onClick: () => Promise<unknown> }) {
  const [busy, setBusy] = useState(false)
  const run = async () => {
    setBusy(true)
    try {
      await onClick()
    } finally {
      setBusy(false)
    }
  }
  return <Button {...props} loading={busy} onClick={() => void run()} />
}

type External = { href: string; children: ReactNode; 'aria-label'?: string }
const elsewhere = { component: 'a', target: '_blank', rel: 'noreferrer' } as const

/** A button to another site, in a new tab. */
export const ExternalButton = (props: External & Pick<ButtonProps, 'variant'>) => (
  <Button startIcon={<Icon name="external" />} {...props} {...elsewhere} />
)

/** A link to another site, in a new tab. */
export const ExternalLink = (props: External) => <Link {...props} {...elsewhere} />
