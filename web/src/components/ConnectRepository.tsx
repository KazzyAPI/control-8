import Box from '@mui/material/Box'
import Typography from '@mui/material/Typography'
import { useState } from 'react'
import type { Schemas } from '../api/client'
import { connectCommand, newRepositoryUrl, newTokenUrl, repositoryError } from '../domain/repository'
import { CopyBlock, ExternalButton, Instructions, Notice, TextInput } from './ui'

/** Connects the repository with the YAML of the apps (SET-003). The token goes from a terminal into the cluster, never through this page. */
export function ConnectRepository({ status }: { status?: Schemas['GitStatus'] }) {
  if (status?.commit) return <Connected status={status} />
  return (
    <>
      <Typography>One repository holds the YAML of every app. Control 8 only reads it.</Typography>
      {status?.enabled && status.error && (
        <Notice tone="error" role="alert" title="GitHub could not be read">
          {status.error}. For 401, 403 or 404, check that the token covers this repository, that the names are right, and that the repository has at least one
          commit.
        </Notice>
      )}
      {status?.enabled && !status.error && <Notice>Connected to a repository. Waiting for the first read.</Notice>}
      <HowToConnect />
      <Typography>
        Whoever can merge can release, so protect the branch. For GitLab or Gitea, see <code>docs/ops/install.md</code>.
      </Typography>
    </>
  )
}

const Connected = ({ status: { error, commit, web_url: web } }: { status: Schemas['GitStatus'] }) => (
  <>
    {error && <Notice>{error}</Notice>}
    <Typography>
      Connected. Last read commit <code>{commit?.slice(0, 12)}</code>.
    </Typography>
    {web && <ExternalButton href={web}>Open repository</ExternalButton>}
  </>
)

function HowToConnect() {
  const [name, setName] = useState('')
  const [branch, setBranch] = useState('main')
  const repository = { name: name.trim(), branch: branch.trim() }
  const wrong = repositoryError(repository)
  return (
    <>
      <Box sx={{ display: 'grid', gap: 2, gridTemplateColumns: { sm: '1fr 1fr' } }}>
        <TextInput label="Repository" hint="organisation/repository, new or existing" error={name && wrong} placeholder="acme/apps" mono value={name} onChange={setName} />
        <TextInput label="Branch" mono value={branch} onChange={setBranch} />
      </Box>
      {!wrong && (
        <Instructions
          steps={[
            <>
              <span>
                Create the repository, with <strong>Add README</strong> ticked. Skip this if you have one.
              </span>
              <ExternalButton href={newRepositoryUrl(repository)}>Create repository</ExternalButton>
            </>,
            <>
              <span>
                Create a read-only token. Under <strong>Only select repositories</strong>, pick this one.
              </span>
              <ExternalButton href={newTokenUrl(repository)}>Create token</ExternalButton>
            </>,
            <>
              <span>
                Run this in a terminal. It asks for the token, stores it in the cluster and restarts Control 8. This page then continues by itself.
              </span>
              <CopyBlock label="connect command" text={connectCommand(repository)} />
            </>,
          ]}
        />
      )}
    </>
  )
}
