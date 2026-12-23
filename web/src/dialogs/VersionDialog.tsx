import Button from '@mui/material/Button'
import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import * as queries from '../api/queries'
import { ConfirmDialog, CopyBlock, ExternalButton, Modal, TextInput } from '../components/ui'
import { versionError } from '../domain/images'
import { releasesOnChecks, releaseText } from '../domain/state'
import { useAct } from '../hooks/useAct'

type VersionDialogProps = { app: Schemas['Asset']; stack: Schemas['Stack']; environment: string; onClose: () => void }

/** Changes the version of an app that lives in Git: here when its YAML leaves the tag out, otherwise in the file (D-169). */
export const VersionDialog = (props: VersionDialogProps) => (props.stack.git?.version == null ? <VersionInFile {...props} /> : <VersionHere {...props} />)

function VersionInFile({ app, environment, onClose }: VersionDialogProps) {
  const web = useQuery(queries.gitops).data?.web_url
  return (
    <Modal
      title={`Change the version in ${environment}`}
      icon="deploy"
      onClose={onClose}
      actions={
        <>
          {web && <ExternalButton href={`${web}/${app.git_path}`}>Open the folder</ExternalButton>}
          <Button variant="contained" onClick={onClose}>
            Done
          </Button>
        </>
      }
    >
      <Typography>The version is written in the YAML, so change the tag there and merge.</Typography>
      <Typography>To release versions from this page or a pipeline instead, write the image without a tag:</Typography>
      <CopyBlock label="image line" text={`image: ${app.image_repo}`} />
    </Modal>
  )
}

/** What happens after somebody named a version. */
function outcomeOf(stack: Schemas['Stack']) {
  if (stack.environment_tier !== 'prod') return 'Deploys right away.'
  return releasesOnChecks(stack) ? releaseText(true) : 'Prepares the version. Someone with production access then releases it from this page.'
}

function VersionHere({ app, stack, environment, onClose }: VersionDialogProps) {
  const act = useAct()
  const [text, setText] = useState('')
  const version = text.trim()
  const wrong = versionError(version)
  const release = () =>
    act(commands.releaseVersion(app.product, app.slug, environment, version), {
      done: `Version ${version} accepted`,
      refresh: [['inventory'], ['current-deployments'], ['deployments', stack.namespace, stack.slug]],
    })
  return (
    <ConfirmDialog
      title={`Release a version to ${environment}`}
      icon="deploy"
      tone="primary"
      submit="Release version"
      description={outcomeOf(stack)}
      phrase={stack.environment_tier === 'prod' && releasesOnChecks(stack) ? stack.namespace : undefined}
      error={wrong}
      onConfirm={release}
      onClose={onClose}
    >
      <TextInput
        label="Version"
        hint={
          <>
            A tag of <code>{app.image_repo}</code>
          </>
        }
        error={version && wrong}
        mono
        autoFocus
        value={text}
        onChange={setText}
      />
    </ConfirmDialog>
  )
}
