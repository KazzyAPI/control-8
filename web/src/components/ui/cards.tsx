import Accordion from '@mui/material/Accordion'
import AccordionDetails from '@mui/material/AccordionDetails'
import AccordionSummary from '@mui/material/AccordionSummary'
import Box from '@mui/material/Box'
import Card from '@mui/material/Card'
import ExpandMore from '@mui/icons-material/ExpandMore'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useId, type ReactNode } from 'react'
import { Icon, type IconName } from './Icon'
import { Initials } from './Initials'
import { Row } from './Page'

type SectionProps = {
  title: ReactNode
  icon?: IconName
  subtitle?: ReactNode
  actions?: ReactNode
  /** Lets a table reach the edges of the card. */
  flush?: boolean
  children?: ReactNode
}

/** One part of a page. A title in words becomes its heading; one that is more than words brings its own. */
export const SectionCard = ({ title, icon, subtitle, actions, flush, children }: SectionProps) => (
  <Card component="section" sx={{ minWidth: 0, display: 'flex', flexDirection: 'column' }}>
    <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center', gap: 1, px: 2, pt: 1.5, pb: children ? 0 : 1.5 }}>
      {icon && <Icon name={icon} color="action" />}
      <Stack sx={{ minWidth: 0 }}>
        {typeof title === 'string' ? <Typography variant="h2">{title}</Typography> : <Row>{title}</Row>}
        {subtitle && <Typography color="textSecondary">{subtitle}</Typography>}
      </Stack>
      {actions && <Row end>{actions}</Row>}
    </Stack>
    {children && (
      <Stack spacing={1.5} sx={{ flex: 1, pt: 1.5, px: flush ? 0 : 2, pb: flush ? 0 : 1.5 }}>
        {children}
      </Stack>
    )}
  </Card>
)

type PersonCardProps = { name: string; title: ReactNode; subtitle: ReactNode; badges?: ReactNode; children?: ReactNode }

/** Something that somebody did or asks for, as one entry of a list. */
export const PersonCard = ({ name, title, subtitle, badges, children }: PersonCardProps) => (
  <Card component="li" sx={{ p: 2, minWidth: 0 }}>
    <Stack spacing={1.5}>
      <Stack direction="row" spacing={1.5} sx={{ alignItems: 'flex-start' }}>
        <Initials name={name} />
        <Box sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
          <Typography component="div" sx={{ fontWeight: 500 }}>
            {title}
          </Typography>
          <Typography color="textSecondary">{subtitle}</Typography>
        </Box>
        {badges && <Row>{badges}</Row>}
      </Stack>
      {children}
    </Stack>
  </Card>
)

type CollapsibleProps = {
  title: string
  icon?: IconName
  open?: boolean
  /** With it, `open` decides at any time and not only at first. */
  onToggle?: (open: boolean) => void
  children: ReactNode
}

/** A part of a page that opens on demand. What it holds is only built once it is open. The ids name the open part after its title. */
export function CollapsibleCard({ title, icon, open = false, onToggle, children }: CollapsibleProps) {
  const id = useId()
  return (
    <Accordion
      {...(onToggle ? { expanded: open, onChange: (_, now) => onToggle(now) } : { defaultExpanded: open })}
      disableGutters
      slotProps={{ heading: { component: 'h2' }, transition: { unmountOnExit: true } }}
    >
      <AccordionSummary
        id={`${id}title`}
        aria-controls={`${id}content`}
        expandIcon={<ExpandMore />}
        sx={{ minHeight: 44, '& .MuiAccordionSummary-content': { my: 1, gap: 1, alignItems: 'center' } }}
      >
        {icon && <Icon name={icon} color="action" />}
        <Typography component="span" variant="h2">
          {title}
        </Typography>
      </AccordionSummary>
      <AccordionDetails sx={{ pt: 0 }}>
        <Stack spacing={1.5}>{children}</Stack>
      </AccordionDetails>
    </Accordion>
  )
}

type EmptyProps = { icon?: IconName; hint?: ReactNode; action?: ReactNode; children: ReactNode }

/** What to show where nothing is, why, and what to do about it. */
export const EmptyState = ({ icon = 'inbox', hint, action, children }: EmptyProps) => (
  <Card variant="outlined" sx={{ p: 3, display: 'flex', flexDirection: 'column', alignItems: 'center', gap: 0.5, textAlign: 'center' }}>
    <Icon name={icon} color="action" fontSize="large" />
    <Typography sx={{ fontWeight: 500 }}>{children}</Typography>
    {hint && (
      <Typography color="textSecondary" sx={{ maxWidth: 420 }}>
        {hint}
      </Typography>
    )}
    {action}
  </Card>
)
