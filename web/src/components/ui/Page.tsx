import Box from '@mui/material/Box'
import Stack from '@mui/material/Stack'
import Typography from '@mui/material/Typography'
import { useEffect, type ReactNode } from 'react'

/** Names the browser tab. */
export function useTitle(title: string) {
  useEffect(() => {
    document.title = `${title} — Control 8`
  }, [title])
}

type PageProps = {
  /** The heading. It holds only the title: people, tests and screen readers find the page by it. */
  title: string
  /** The text of the browser tab, where the heading is not enough. */
  tab?: string
  subtitle?: ReactNode
  badges?: ReactNode
  actions?: ReactNode
  children?: ReactNode
}

/** A screen: one line with its title, state and actions, and its parts below. */
export function Page({ title, tab = title, subtitle, badges, actions, children }: PageProps) {
  useTitle(tab)
  return (
    <Stack spacing={1.5}>
      <Stack component="header" direction="row" useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center', columnGap: 1.5, rowGap: 0.5, minHeight: 32 }}>
        <Typography variant="h1" sx={{ overflowWrap: 'anywhere' }}>
          {title}
        </Typography>
        {badges}
        {subtitle && <Box sx={{ color: 'text.secondary', minWidth: 0 }}>{subtitle}</Box>}
        {actions && <Row end>{actions}</Row>}
      </Stack>
      {children}
    </Stack>
  )
}

type RowProps = {
  /** Moves the row to the far side of its line. */
  end?: boolean
  /** Moves the row to the bottom of its card, so that the buttons of cards next to each other line up. */
  bottom?: boolean
  children: ReactNode
}

/** Things next to each other that wrap when there is no room. */
export const Row = ({ end, bottom, children }: RowProps) => (
  <Stack direction="row" useFlexGap sx={{ flexWrap: 'wrap', alignItems: 'center', gap: 1, ml: end ? { sm: 'auto' } : 0, '&&': bottom ? { mt: 'auto', pt: 1 } : {} }}>
    {children}
  </Stack>
)

/** Cards next to each other, as many as fit. Those in one line are equally tall. */
export const CardGrid = ({ min = '17rem', label, children }: { min?: string; label?: string; children: ReactNode }) => (
  <Box
    component="ul"
    aria-label={label}
    sx={{ display: 'grid', gap: 1.5, gridTemplateColumns: `repeat(auto-fill, minmax(min(${min}, 100%), 1fr))`, m: 0, p: 0, listStyle: 'none', '& > li > *': { height: 1 } }}
  >
    {children}
  </Box>
)

/** Two columns on a wide screen, one below the other on a narrow one. */
export const Columns = ({ children }: { children: ReactNode }) => (
  <Box sx={{ display: 'grid', gap: 1.5, alignItems: 'start', gridTemplateColumns: { xs: 'minmax(0, 1fr)', lg: 'repeat(2, minmax(0, 1fr))' } }}>{children}</Box>
)

const HIDDEN = { position: 'absolute', width: '1px', height: '1px', m: '-1px', overflow: 'hidden', clipPath: 'inset(50%)', whiteSpace: 'nowrap' } as const

/** Text for screen readers only. With `below`, everybody sees it on screens from that width on. */
export const Hidden = ({ below, children }: { below?: 'sm' | 'md'; children: ReactNode }) => (
  <Box component="span" sx={below ? (theme) => ({ [theme.breakpoints.down(below)]: HIDDEN }) : HIDDEN}>
    {children}
  </Box>
)
