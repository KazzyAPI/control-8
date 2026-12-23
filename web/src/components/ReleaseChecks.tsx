import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import type { Schemas } from '../api/client'
import type { Tone } from '../domain/state'
import { Timeline } from './ui'

type Check = Schemas['ReleaseCheck']
type Scan = NonNullable<Check['images']>[number]

const NAMES: Record<Check['name'], string> = {
  policy: 'Policy',
  pinned: 'Image pinned',
  scan: 'Vulnerabilities',
  rollback: 'Automatic rollback',
}

const RESULTS: Record<Check['status'], { tone: Tone; text: string }> = {
  passed: { tone: 'success', text: 'passed' },
  failed: { tone: 'error', text: 'blocked' },
  exception: { tone: 'warning', text: 'exception' },
  skipped: { tone: 'info', text: 'skipped' },
}

const SEVERITIES = ['critical', 'high', 'medium', 'low', 'unknown'] as const

const found = (scan: Scan) =>
  SEVERITIES.filter((severity) => scan[severity])
    .map((severity) => `${scan[severity]} ${severity}`)
    .join(', ') || 'none found'

/** What the checks of a production release found (D-158). */
export const ReleaseChecks = ({ checks }: { checks: Check[] }) => (
  <Timeline
    label="Release checks"
    items={checks.map(({ name, status, detail, images = [] }) => ({
      id: name,
      tone: RESULTS[status].tone,
      content: (
        <Stack spacing={1}>
          <Typography>
            <strong>
              {NAMES[name]}: {RESULTS[status].text}.
            </strong>{' '}
            {detail}
          </Typography>
          {images.map((scan) => (
            <Typography key={scan.image} component="div" sx={{ overflowWrap: 'anywhere' }}>
              <code>{scan.image}</code>
              <br />
              {found(scan)}
            </Typography>
          ))}
        </Stack>
      ),
    }))}
  />
)
