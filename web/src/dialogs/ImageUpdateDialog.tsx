import Typography from '@mui/material/Typography'
import { useState } from 'react'
import { useNavigate } from 'react-router'
import type { Schemas } from '../api/client'
import * as commands from '../api/commands'
import { ConfirmDialog, TextInput } from '../components/ui'
import { imageName, imageTag, versionError } from '../domain/images'
import { releasesOnChecks, releaseText } from '../domain/state'
import { useAct } from '../hooks/useAct'

/** One container of a stack, and the image it runs. */
export type ContainerRef = { workload: string; container: string; image: string }

type ImageUpdateProps = ContainerRef & { stack: Schemas['Stack']; onClose: () => void }

/** Changes the version of one container. */
export function ImageUpdateDialog({ stack, workload, container, image, onClose }: ImageUpdateProps) {
  const act = useAct()
  const navigate = useNavigate()
  const current = imageTag(image)
  const [text, setText] = useState(current === 'latest' ? '' : current)
  const version = text.trim()
  const wrong = versionError(version)
  const prod = stack.environment_tier === 'prod'
  const send = (reason: string) => {
    const body = { workload, container, image: `${imageName(image)}:${version}`, reason, confirm_environment_tier: stack.environment_tier }
    return act(commands.updateImage(stack, body), {
      done: 'Image update requested',
      refresh: [['deployments', stack.namespace, stack.slug]],
      next: ({ id }) => navigate(`/deployments/${id}`),
      ask: (scan_exception) => commands.updateImage(stack, { ...body, scan_exception }),
    })
  }
  return (
    <ConfirmDialog
      title={`Update image of ${workload} / ${container}`}
      icon="deploy"
      tone={prod ? 'error' : 'primary'}
      submit={prod ? 'Update image on PROD' : 'Update image'}
      description={prod && releaseText(releasesOnChecks(stack))}
      error={wrong}
      askReason
      phrase={prod ? stack.namespace : undefined}
      onConfirm={send}
      onClose={onClose}
    >
      <Typography component="code">{imageName(image)}</Typography>
      <TextInput label="Version" error={version && wrong} mono value={text} onChange={setText} />
    </ConfirmDialog>
  )
}
