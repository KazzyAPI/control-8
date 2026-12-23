import Typography from '@mui/material/Typography'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { CheckList, CopyBlock, ExternalButton, Instructions, Modal, Notice, TextInput } from '../components/ui'
import { environmentOptions } from '../domain/names'
import { APP_FILE, editUrl, pipelineLines, repositoryError, workflow } from '../domain/repository'

type PipelineDialogProps = {
  app: Schemas['Asset']
  /** The environments the app runs in. */
  environments: Schemas['Environment'][]
  /** Whether the YAML leaves the version open already. */
  versioned: boolean
  onClose: () => void
}

/** Shows how GitHub Actions releases an app with its own identity. The YAML says which repository may, and where (D-170). */
export function PipelineDialog({ app, environments, versioned, onClose }: PipelineDialogProps) {
  const url = editUrl(useQuery(queries.gitops).data?.web_url, app.git_path ?? '')
  const [repository, setRepository] = useState('')
  const [chosen, setChosen] = useState(environments.filter((it) => it.effective_tier !== 'prod').map((it) => it.name))
  const wrong = repositoryError({ name: repository, branch: 'main' })
  const prod = environments.some((it) => it.effective_tier === 'prod' && chosen.includes(it.name))
  return (
    <Modal title="Release from GitHub Actions" icon="deploy" wide onClose={onClose}>
      <Typography>
        The workflow signs in with its own GitHub identity, so there is no password or token to store. GitHub's runners must be able to reach{' '}
        <code>{location.origin}</code>; otherwise use a self-hosted runner.
      </Typography>
      <TextInput
        label="Repository that builds the image"
        hint="organisation/repository"
        error={repository && wrong}
        placeholder="acme/cart"
        mono
        value={repository}
        onChange={(text) => setRepository(text.trim())}
      />
      <CheckList label="Environments it may release to" value={chosen} options={environmentOptions(environments)} onChange={setChosen} />
      {prod && (
        <Notice>
          Production keeps its rules: <code>accessLevel: prod</code> in the YAML, and the checks or a person's approval.
        </Notice>
      )}
      {!wrong && chosen.length > 0 && (
        <Instructions
          steps={[
            !versioned && (
              <>
                <span>In the app's manifest, write the image without a tag, so the pipeline sets the version.</span>
                <CopyBlock label="image line" text={`image: ${app.image_repo}`} />
              </>
            ),
            <>
              <span>
                Add this to{' '}
                <code>
                  {app.git_path}/{APP_FILE}
                </code>{' '}
                and merge. Only the <code>main</code> branch may release, unless you add a <code>ref</code>.
              </span>
              <CopyBlock label={`lines for ${APP_FILE}`} text={pipelineLines(repository, chosen)} />
              {url && <ExternalButton href={url}>Edit {APP_FILE}</ExternalButton>}
            </>,
            <>
              <span>
                Add <code>.github/workflows/release.yaml</code> to {repository}.
              </span>
              <CopyBlock label="workflow" text={workflow(location.origin, app.product, app.slug, chosen)} />
            </>,
          ]}
        />
      )}
    </Modal>
  )
}
