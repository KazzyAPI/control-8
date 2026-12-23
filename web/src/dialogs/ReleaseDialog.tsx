import Typography from '@mui/material/Typography'
import type { Schemas } from '../api/client'
import { ConfirmDialog, Notice } from '../components/ui'
import { imageRefs, unpinned } from '../domain/images'
import { automatic, releaseText } from '../domain/state'
import { useRelease } from '../hooks/useRelease'

type ReleaseDialogProps = { stack: Schemas['Stack']; revision: Schemas['Revision']; name: string; onClose: () => void }

/** Releases the revision that Git prepared. */
export function ReleaseDialog({ stack, revision, name, onClose }: ReleaseDialogProps) {
  const release = useRelease()
  const prod = stack.environment_tier === 'prod'
  return (
    <ConfirmDialog
      title={`Release to ${name}`}
      icon="deploy"
      tone="primary"
      submit="Release"
      phrase={prod ? stack.namespace : undefined}
      description={prod && releaseText(automatic(stack, revision.safety_profile))}
      onConfirm={() => release({ stack, revision })}
      onClose={onClose}
    >
      {imageRefs(revision.manifests_input ?? '').map((ref) => (
        <Typography key={ref} component="code">
          {unpinned(ref)}
        </Typography>
      ))}
      {revision.safety_profile === 'as_is' && <Notice tone="warning">This version has no automatic rollback.</Notice>}
    </ConfirmDialog>
  )
}
