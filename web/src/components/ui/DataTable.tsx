import IconButton from '@mui/material/IconButton'
import ListItemIcon from '@mui/material/ListItemIcon'
import Menu from '@mui/material/Menu'
import MenuItem from '@mui/material/MenuItem'
import Pagination from '@mui/material/Pagination'
import Paper from '@mui/material/Paper'
import Table from '@mui/material/Table'
import TableBody from '@mui/material/TableBody'
import TableCell from '@mui/material/TableCell'
import TableContainer from '@mui/material/TableContainer'
import TableHead from '@mui/material/TableHead'
import TableRow from '@mui/material/TableRow'
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { EmptyState } from './cards'
import { Icon, type IconName } from './Icon'
import { Loading } from './Loading'
import { Hidden } from './Page'
import { RouterLink } from './RouterLink'

/** One column. `rowHeader` marks the cell that names the row; `hideBelow` drops the column on narrow screens. */
export type Column<T> = {
  key: string
  /** What the column holds. Without it the column holds buttons, and only screen readers hear a name for it. */
  header?: string
  cell: (row: T) => ReactNode
  rowHeader?: boolean
  hideBelow?: 'sm' | 'md' | 'lg'
  align?: 'right'
}

/** Something to do with one row. */
export type RowAction = { text: string; icon?: IconName; href?: string; onClick?: () => void }

const visibility = ({ hideBelow }: Pick<Column<never>, 'hideBelow'>) => hideBelow && { display: { xs: 'none', [hideBelow]: 'table-cell' } }

/** Counts the changes of a value since the first one. */
function useChanges(value: string) {
  const last = useRef(value)
  const [changes, setChanges] = useState(0)
  useEffect(() => {
    if (last.current === value) return
    last.current = value
    setChanges((n) => n + 1)
  }, [value])
  return changes
}

type RowProps<T> = { row: T; columns: Column<T>[]; signature: string; actions?: ReactNode }

/** A row that flashes when its signature changes (UI-024). The new key restarts the animation. */
function Row<T>({ row, columns, signature, actions }: RowProps<T>) {
  const changes = useChanges(signature)
  return (
    <TableRow key={changes} hover className={changes ? 'flash' : undefined}>
      {columns.map((column) => (
        <TableCell
          key={column.key}
          align={column.align}
          {...(column.rowHeader ? { component: 'th', scope: 'row' } : {})}
          sx={{ ...visibility(column), fontWeight: column.rowHeader ? 500 : undefined }}
        >
          {column.cell(row)}
        </TableCell>
      ))}
      {actions && (
        <TableCell align="right" padding="none">
          {actions}
        </TableCell>
      )}
    </TableRow>
  )
}

const ACTIONS = <Hidden>Actions</Hidden>

type DataTableProps<T> = {
  label: string
  columns: Column<T>[]
  /** Undefined while the rows are on their way. */
  rows?: T[]
  rowKey: (row: T) => string
  /** What makes a row flash when it changes. */
  signature?: (row: T) => string
  rowActions?: (row: T) => { label: string; items: RowAction[] }
  empty?: ReactNode
  maxHeight?: string
}

/** A table that scrolls inside its own focusable frame (UI-004), with its header in view. */
export function DataTable<T>({ label, columns, rows, rowKey, signature, rowActions, empty, maxHeight = '70vh' }: DataTableProps<T>) {
  if (!rows) return <Loading />
  if (!rows.length) return empty ?? <EmptyState>Nothing to show</EmptyState>
  return (
    <TableContainer component={Paper} tabIndex={0} role="region" aria-label={label} sx={{ maxHeight }}>
      <Table>
        <TableHead>
          <TableRow>
            {columns.map((column) => (
              <TableCell key={column.key} align={column.align} sx={visibility(column)}>
                {column.header ?? ACTIONS}
              </TableCell>
            ))}
            {rowActions && (
              <TableCell padding="none">{ACTIONS}</TableCell>
            )}
          </TableRow>
        </TableHead>
        <TableBody>
          {rows.map((row) => (
            <Row
              key={rowKey(row)}
              row={row}
              columns={columns}
              signature={signature?.(row) ?? ''}
              actions={rowActions && <RowMenu {...rowActions(row)} />}
            />
          ))}
        </TableBody>
      </Table>
    </TableContainer>
  )
}

function RowMenu({ label, items }: { label: string; items: RowAction[] }) {
  const [anchor, setAnchor] = useState<HTMLElement | null>(null)
  const close = () => setAnchor(null)
  return (
    <>
      <IconButton aria-label={label} aria-haspopup="menu" onClick={(event) => setAnchor(event.currentTarget)}>
        <Icon name="more" />
      </IconButton>
      <Menu open={!!anchor} anchorEl={anchor} onClose={close}>
        {items.map(({ text, icon, href, onClick }) => (
          <MenuItem
            key={text}
            {...(href ? { component: RouterLink, href } : {})}
            onClick={() => {
              close()
              onClick?.()
            }}
          >
            {icon && (
              <ListItemIcon>
                <Icon name={icon} />
              </ListItemIcon>
            )}
            {text}
          </MenuItem>
        ))}
      </Menu>
    </>
  )
}

/** Splits a list into pages. A page that is gone shows the last one instead. */
export function usePages<T>(items: T[], size: number) {
  const [wanted, setPage] = useState(1)
  const pages = Math.max(1, Math.ceil(items.length / size))
  const page = Math.min(wanted, pages)
  return {
    shown: items.slice((page - 1) * size, page * size),
    pager: pages > 1 && <Pagination size="small" count={pages} page={page} onChange={(_, to) => setPage(to)} sx={{ alignSelf: 'center' }} />,
  }
}
