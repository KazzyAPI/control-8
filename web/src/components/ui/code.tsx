import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Stack from '@mui/material/Stack'
import type { ReactNode } from 'react'
import { foldDiff, type DiffLine } from '../../domain/diff'
import { Icon } from './Icon'
import { useToast } from './Toast'

/** Text as it is, in a frame that scrolls. It is shown as text and never interpreted (UI-003). */
export const CodeBlock = ({ label, maxHeight = '22rem', children }: { label: string; maxHeight?: string; children: ReactNode }) => (
  <Box
    component="pre"
    tabIndex={0}
    role="region"
    aria-label={label}
    sx={{ m: 0, p: 1.5, maxHeight, overflow: 'auto', borderRadius: 1, border: 1, borderColor: 'divider', bgcolor: 'background.default' }}
  >
    {children}
  </Box>
)

/** Text to copy. Browsers only allow the button over https or on this computer. */
export function CopyBlock({ label, text }: { label: string; text: string }) {
  const { toast } = useToast()
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      toast('Copied')
    } catch {
      toast('This browser blocked copying. Select the text instead.', 'error')
    }
  }
  return (
    <Stack spacing={1} sx={{ minWidth: 0, alignItems: 'flex-start', '& pre': { alignSelf: 'stretch' } }}>
      <CodeBlock label={label}>{text}</CodeBlock>
      <Button startIcon={<Icon name="copy" />} aria-label={`Copy ${label}`} onClick={() => void copy()}>
        Copy
      </Button>
    </Stack>
  )
}

const MARKS: Record<DiffLine['mark'], { color?: string; bgcolor?: string }> = {
  '+': { color: 'var(--mui-palette-Alert-successColor)', bgcolor: 'var(--mui-palette-Alert-successStandardBg)' },
  '-': { color: 'var(--mui-palette-Alert-errorColor)', bgcolor: 'var(--mui-palette-Alert-errorStandardBg)' },
  '~': { color: 'var(--mui-palette-Alert-warningColor)', bgcolor: 'var(--mui-palette-Alert-warningStandardBg)' },
  '…': { color: 'text.secondary' },
  ' ': {},
}

/** The changed lines of a unified diff with a little around them. The signs say what the colours do (UI-032). */
export function DiffView({ label, diff }: { label: string; diff: string }) {
  const lines = foldDiff(diff)
  if (!lines.length) return <Box>Nothing changed.</Box>
  return (
    <CodeBlock label={label}>
      {lines.map(({ mark, text }, index) => (
        <Box component="span" key={index} sx={{ display: 'block', minWidth: 'max-content', ...MARKS[mark] }}>
          {mark} {text}
        </Box>
      ))}
    </CodeBlock>
  )
}
