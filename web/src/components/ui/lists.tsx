import Box from '@mui/material/Box'
import CircularProgress from '@mui/material/CircularProgress'
import MuiStepper from '@mui/material/Stepper'
import Stack from '@mui/material/Stack'
import Step from '@mui/material/Step'
import StepLabel from '@mui/material/StepLabel'
import Typography from '@mui/material/Typography'
import type { ReactNode } from 'react'
import type { Tone } from '../../domain/state'

/** Facts about one thing, as many next to each other as fit. A fact without a value shows a dash. */
export const Facts = ({ facts }: { facts: Record<string, ReactNode> }) => (
  <Box component="dl" sx={{ display: 'flex', flexWrap: 'wrap', columnGap: 5, rowGap: 1.5, m: 0 }}>
    {Object.entries(facts).map(([label, value]) => (
      <Box key={label} sx={{ minWidth: 0 }}>
        <Typography component="dt" variant="caption" color="textSecondary">
          {label}
        </Typography>
        <Typography component="dd" sx={{ m: 0, fontWeight: 500, overflowWrap: 'anywhere' }}>
          {value || '—'}
        </Typography>
      </Box>
    ))}
  </Box>
)

/** One entry of a timeline. */
export type TimelineItem = { id: string | number; tone?: Tone | 'primary'; busy?: boolean; content: ReactNode }

/** Things that happened or have to happen, one below the other, joined by a line. */
export const Timeline = ({ label, items }: { label: string; items: TimelineItem[] }) => (
  <Box component="ol" aria-label={label} sx={{ listStyle: 'none', m: 0, p: 0 }}>
    {items.map(({ id, tone, busy, content }) => (
      <Box
        component="li"
        key={id}
        sx={{
          position: 'relative',
          pl: 3,
          py: 0.5,
          '&:not(:last-of-type)::before': { content: '""', position: 'absolute', left: 6, top: 16, bottom: -8, borderLeft: 2, borderColor: 'divider' },
        }}
      >
        <Box component="span" aria-hidden sx={{ position: 'absolute', left: 1, top: 8, display: 'flex', bgcolor: 'background.paper', borderRadius: '50%' }}>
          {busy ? <CircularProgress size={12} /> : <Box sx={{ width: 12, height: 12, borderRadius: '50%', bgcolor: tone ? `${tone}.main` : 'action.disabled' }} />}
        </Box>
        {content}
      </Box>
    ))}
  </Box>
)

/** What to do, one thing after the other. Steps that do not apply are left out. */
export const Instructions = ({ steps }: { steps: ReactNode[] }) => (
  <Box component="ol" sx={{ m: 0, pl: 2.5, display: 'grid', gridTemplateColumns: 'minmax(0, 1fr)', gap: 2 }}>
    {steps.filter(Boolean).map((step, index) => (
      <Box component="li" key={index} sx={{ pl: 0.5 }}>
        <Stack spacing={1} sx={{ minWidth: 0, alignItems: 'flex-start', '& > *': { maxWidth: 1 } }}>
          {step}
        </Stack>
      </Box>
    ))}
  </Box>
)

/** One step of a process. The first step that is not done is the current one. */
export type StepItem = { label: string; done: boolean; failed?: boolean }

/** How far a process has come. */
export const Stepper = ({ label, steps }: { label: string; steps: StepItem[] }) => (
  <MuiStepper aria-label={label} activeStep={steps.findIndex((step) => !step.done)}>
    {steps.map((step) => (
      <Step key={step.label} completed={step.done && !step.failed}>
        <StepLabel error={step.failed}>{step.label}</StepLabel>
      </Step>
    ))}
  </MuiStepper>
)
