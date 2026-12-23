import { useState } from 'react'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import { ConfirmDialog, TextInput } from '../components/ui'
import { withReplicas } from '../domain/manifests'
import { automatic, releaseText } from '../domain/state'
import { useAct } from '../hooks/useAct'
import { useRelease } from '../hooks/useRelease'

type ScaleDialogProps = { stack: Schemas['Stack']; revision: Schemas['Revision']; copies: number; onClose: () => void }

/** Saves a revision in which only the number of copies differs, and deploys it. */
export function ScaleDialog({ stack, revision, copies, onClose }: ScaleDialogProps) {
  const act = useAct()
  const release = useRelease()
  const [text, setText] = useState(String(copies))
  const wanted = /^\d+$/.test(text.trim()) ? Number(text) : null
  const manifests = wanted === null ? null : withReplicas(revision.manifests_input ?? '', wanted)
  const { safety_profile, number, database_services } = revision
  const prod = stack.environment_tier === 'prod'
  const scale = () =>
    act(commands.createRevision(stack, { safety_profile, manifests: manifests ?? '', base_revision: number, database_services }), {
      refresh: [['revisions', stack.namespace, stack.slug]],
      next: (scaled) => release({ stack, revision: scaled }),
    })
  return (
    <ConfirmDialog
      title={`Scale ${stack.slug}`}
      icon="layers"
      tone="primary"
      submit={`Scale to ${wanted ?? '…'}`}
      description={prod && releaseText(automatic(stack, safety_profile))}
      error={!manifests ? 'Replicas must be a whole number' : wanted === copies ? `It has ${copies} already` : null}
      phrase={prod ? stack.namespace : undefined}
      onConfirm={scale}
      onClose={onClose}
    >
      <TextInput label="Replicas" type="number" value={text} onChange={setText} autoFocus />
    </ConfirmDialog>
  )
}
