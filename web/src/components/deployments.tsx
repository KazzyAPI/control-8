import Link from '@mui/material/Link'
import type { Schemas } from '../api/client'
import { momentOf, requesterOf, resultOf } from '../domain/state'
import { moment } from '../domain/time'
import { ProfileBadge, StateBadge, type Column } from './ui'

type Deployment = Schemas['Deployment']

/** How a deployment went, in a word. */
export function ResultBadge({ deployment }: { deployment: Pick<Deployment, 'status'> }) {
  const { tone, text } = resultOf(deployment)
  return <StateBadge tone={tone} label={text} />
}

/** The columns that lists of releases are put together from. */
export const RELEASE = {
  when: {
    key: 'when',
    header: 'When',
    rowHeader: true,
    cell: (it) => <Link href={`/deployments/${it.id}`}>{momentOf(it) ? moment(momentOf(it)) : 'Not started'}</Link>,
  },
  app: { key: 'app', header: 'App', cell: (it) => it.application },
  where: { key: 'where', header: 'Where', cell: (it) => it.environment ?? it.namespace },
  revision: { key: 'revision', header: 'Revision', cell: ({ action, revision }) => (action === 'teardown' ? 'Removed' : (revision ?? '—')) },
  profile: { key: 'profile', header: 'Safety profile', hideBelow: 'md', cell: (it) => <ProfileBadge profile={it.safety_profile} /> },
  by: { key: 'by', header: 'By', hideBelow: 'md', cell: requesterOf },
  result: { key: 'result', header: 'Result', cell: (it) => <ResultBadge deployment={it} /> },
} satisfies Record<string, Column<Deployment>>
