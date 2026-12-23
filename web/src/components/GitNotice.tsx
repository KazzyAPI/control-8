import { useQuery } from '@tanstack/react-query'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import type { Tone } from '../domain/state'
import { ExternalButton, Notice } from './ui'

type GitState = Schemas['GitState']

const LOOK: Record<NonNullable<GitState['status']>, { tone: Tone; title: string }> = {
  synced: { tone: 'info', title: 'Managed in Git' },
  locked: { tone: 'info', title: 'Non-prod only' },
  waiting: { tone: 'warning', title: 'Git: waiting' },
  held: { tone: 'warning', title: 'Git: held back' },
  blocked: { tone: 'error', title: 'Git: blocked' },
  failed: { tone: 'error', title: 'Git: failed' },
}

/** Says that an app lives in Git, how that stands, and where to change it (D-160). */
export function GitNotice({ git: { path, status, message } }: { git: GitState }) {
  const web = useQuery(queries.gitops).data?.web_url
  return (
    <Notice {...LOOK[status ?? 'synced']} action={web && <ExternalButton href={`${web}/${path}`}>Open the folder</ExternalButton>}>
      {message} To change this app, edit <code>{path}</code> and merge.
    </Notice>
  )
}
