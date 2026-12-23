import Button from '@mui/material/Button'
import { useState, type ReactNode } from 'react'
import { useNavigate } from 'react-router'
import { requiredError } from '../domain/validate'
import { BlockedContext, type BlockedRelease } from '../hooks/blocked'
import { useAct } from '../hooks/useAct'
import { ReleaseChecks } from './ReleaseChecks'
import { FormDialog, Modal, Notice, TextInput } from './ui'

/** Lets any deploy button show why the checks refused its release. */
export function BlockedProvider({ children }: { children: ReactNode }) {
  const [blocked, setBlocked] = useState<BlockedRelease | null>(null)
  return (
    <BlockedContext value={setBlocked}>
      {children}
      {blocked && <BlockedDialog {...blocked} onClose={() => setBlocked(null)} />}
    </BlockedContext>
  )
}

/** What failed, and for known vulnerabilities a way to ask for an exception (REL-004, REL-007). */
function BlockedDialog({ problem, ask, onClose }: BlockedRelease & { onClose: () => void }) {
  const act = useAct()
  const navigate = useNavigate()
  const [reason, setReason] = useState('')
  const frame = { title: 'Release blocked', icon: 'shield', wide: true, onClose } as const
  const findings = (
    <>
      <Notice tone="error" role="alert">
        {problem.detail}
      </Notice>
      <ReleaseChecks checks={problem.checks ?? []} />
    </>
  )
  if (!ask || problem.code !== 'image_vulnerable') {
    return (
      <Modal {...frame} actions={<Button onClick={onClose}>Close</Button>}>
        {findings}
      </Modal>
    )
  }
  const send = () =>
    act(ask(reason.trim()), { done: 'Exception requested', next: (deployment) => navigate(`/deployments/${deployment.id}`) })
  return (
    <FormDialog {...frame} submit="Ask for an exception" tone="warning" error={requiredError(reason, 'A reason')} onSubmit={send}>
      {findings}
      <ExceptionInput value={reason} onChange={setReason} />
    </FormDialog>
  )
}

/** Asks why known vulnerabilities are acceptable. */
export const ExceptionInput = (props: { value: string; onChange: (value: string) => void }) => (
  <TextInput
    label="Why is this acceptable?"
    hint="Someone else reviews the findings and your reason. The exception covers only the findings listed here."
    {...props}
  />
)
