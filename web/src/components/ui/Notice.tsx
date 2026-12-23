import Alert from '@mui/material/Alert'
import AlertTitle from '@mui/material/AlertTitle'
import type { ReactNode } from 'react'
import type { Tone } from '../../domain/state'

type NoticeProps = {
  tone?: Tone
  title?: ReactNode
  action?: ReactNode
  onDismiss?: () => void
  /** `alert` interrupts a screen reader; keep it for errors that somebody has to hear now. */
  role?: 'status' | 'alert'
  children?: ReactNode
}

/** Something the person should know, inside the page. */
export const Notice = ({ tone = 'info', title, action, onDismiss, role = 'status', children }: NoticeProps) => (
  <Alert severity={tone} role={role} action={action} onClose={onDismiss} closeText="Dismiss">
    {title && <AlertTitle>{title}</AlertTitle>}
    {children}
  </Alert>
)

/** The error of a form. */
export const FormError = ({ text }: { text: string | null }) => (text ? <Notice tone="error" role="alert">{text}</Notice> : null)
