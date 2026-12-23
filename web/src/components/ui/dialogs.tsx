import Box from '@mui/material/Box'
import Button, { type ButtonProps } from '@mui/material/Button'
import Dialog from '@mui/material/Dialog'
import DialogActions from '@mui/material/DialogActions'
import DialogContent from '@mui/material/DialogContent'
import DialogTitle from '@mui/material/DialogTitle'
import IconButton from '@mui/material/IconButton'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useId, useState, type ReactNode } from 'react'
import { requiredError } from '../../domain/validate'
import { useSubmit } from '../../hooks/useSubmit'
import { PhraseInput, phraseError } from './forms'
import { Icon, type IconName } from './Icon'
import { TextInput } from './inputs'
import { FormError } from './Notice'

type ModalProps = {
  title: string
  icon?: IconName
  wide?: boolean
  onClose: () => void
  actions?: ReactNode
  children: ReactNode
}

/** A dialog. The focus stays inside, Escape closes it, and it goes back to where it was (UI-030). */
export function Modal({ title, icon, wide, onClose, actions, children }: ModalProps) {
  const id = useId()
  return (
    <Dialog open onClose={onClose} maxWidth={wide ? 'md' : 'sm'} aria-labelledby={id}>
      <DialogTitle component="div" sx={{ display: 'flex', alignItems: 'center', gap: 1, pr: 1.5, py: 1.5 }}>
        {icon && <Icon name={icon} color="primary" />}
        <Typography id={id} variant="h2" sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
          {title}
        </Typography>
        <IconButton aria-label="Close dialog" onClick={onClose}>
          <Icon name="close" />
        </IconButton>
      </DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          {children}
        </Stack>
      </DialogContent>
      {actions && <DialogActions sx={{ px: 3, pb: 2 }}>{actions}</DialogActions>}
    </Dialog>
  )
}

type FormDialogProps = Omit<ModalProps, 'actions'> & {
  submit: string
  tone?: 'primary' | 'warning' | 'error'
  /** Why the form cannot be sent yet. It shows once somebody tries. */
  error: string | null
  /** Sends the form, and says whether the dialog can close. */
  onSubmit: () => Promise<boolean>
}

/** A form in a dialog. */
export function FormDialog({ submit, tone = 'primary', error, onSubmit, onClose, children, ...modal }: FormDialogProps) {
  const id = useId()
  const form = useSubmit(error, async () => {
    if (await onSubmit()) onClose()
  })
  return (
    <Modal
      {...modal}
      onClose={onClose}
      actions={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button type="submit" form={id} variant="contained" color={tone} loading={form.busy}>
            {submit}
          </Button>
        </>
      }
    >
      <Stack component="form" id={id} noValidate onSubmit={form.submit} spacing={2}>
        {children}
        <FormError text={form.error} />
      </Stack>
    </Modal>
  )
}

type ConfirmProps = {
  title: string
  icon?: IconName
  description?: ReactNode
  submit: string
  tone?: 'primary' | 'warning' | 'error'
  /** A name to type before the button works. */
  phrase?: string
  /** Asks why; the answer goes into the audit log. */
  askReason?: boolean
  /** What else has to be right first. */
  error?: string | null
  onConfirm: (reason: string) => Promise<boolean>
  onClose: () => void
  children?: ReactNode
}

/** Asks before something that is hard to undo. */
export function ConfirmDialog({ icon = 'warning', tone = 'error', description, phrase, askReason, error, onConfirm, children, ...dialog }: ConfirmProps) {
  const [reason, setReason] = useState('')
  const [typed, setTyped] = useState('')
  return (
    <FormDialog
      {...dialog}
      icon={icon}
      tone={tone}
      error={error ?? (askReason ? requiredError(reason, 'Reason') : null) ?? phraseError(typed, phrase)}
      onSubmit={() => onConfirm(reason.trim())}
    >
      {description && <Box>{description}</Box>}
      {children}
      {askReason && <TextInput label="Reason" value={reason} onChange={setReason} autoFocus />}
      {phrase && <PhraseInput phrase={phrase} value={typed} onChange={setTyped} />}
    </FormDialog>
  )
}

type DialogButtonProps = Omit<ButtonProps, 'onClick'> & { dialog: (close: () => void) => ReactNode }

/** A button that opens a dialog. */
export function DialogButton({ dialog, ...button }: DialogButtonProps) {
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button {...button} onClick={() => setOpen(true)} />
      {open && dialog(() => setOpen(false))}
    </>
  )
}

/** A button that asks before it does what it says. */
export const ConfirmButton = ({ confirm, ...button }: Omit<DialogButtonProps, 'dialog'> & { confirm: Omit<ConfirmProps, 'onClose'> }) => (
  <DialogButton color="error" {...button} dialog={(close) => <ConfirmDialog {...confirm} onClose={close} />} />
)
