import Badge from '@mui/material/Badge'
import Chip from '@mui/material/Chip'
import Drawer from '@mui/material/Drawer'
import IconButton from '@mui/material/IconButton'
import List from '@mui/material/List'
import ListItem from '@mui/material/ListItem'
import ListItemButton from '@mui/material/ListItemButton'
import ListItemIcon from '@mui/material/ListItemIcon'
import ListItemText from '@mui/material/ListItemText'
import ListSubheader from '@mui/material/ListSubheader'
import { useQuery } from '@tanstack/react-query'
import { Fragment, useState } from 'react'
import { useLocation } from 'react-router'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'
import { approves, can, decidesAccess, UNASSIGNED } from '../domain/access'
import { productName } from '../domain/names'
import { useSession } from '../hooks/useSession'
import { Hidden, Icon, type IconName } from './ui'

/** The product that a page belongs to, and which part of it. */
type ActiveProduct = { slug: string; name: string; section: 'apps' | 'environments' | 'team' | 'new' }

type NavItem = { to: string; text: string; icon: IconName; count?: number; active?: boolean }
type NavGroup = { title?: string; items: NavItem[] }

const ADMINISTRATION: NavItem[] = [
  { to: '/setup', text: 'Setup', icon: 'setup' },
  { to: '/admin/access', text: 'People', icon: 'team' },
  { to: '/admin/policy', text: 'Policy', icon: 'shield' },
  { to: '/admin/targets', text: 'Clusters', icon: 'cluster' },
  { to: '/access/active', text: 'All production access', icon: 'lock' },
  { to: '/audit', text: 'Audit', icon: 'audit' },
]

/** The items that hold for this person. */
const allowed = (items: [may: boolean, item: NavItem][]) => items.flatMap(([may, item]) => (may ? [item] : []))

/** The side menu: only what this person can use, with the product they are in near the top and administration last (UI-060). */
export function navGroups(me: Schemas['Principal'], waiting: number, product?: ActiveProduct): NavGroup[] {
  const roles = [...me.memberships, ...me.namespaces].map(({ role }) => role)
  const groups: NavGroup[] = [
    { items: [{ to: '/', text: 'Products', icon: 'product' }] },
    { title: product?.name, items: product ? productItems(me, product) : [] },
    {
      title: 'You',
      items: allowed([
        [me.global_admin || approves(me) || roles.includes('admin'), { to: '/approvals', text: 'Approvals', icon: 'approvals', count: waiting }],
        [me.global_admin || roles.some((role) => role !== 'viewer'), { to: '/access', text: 'My production access', icon: 'key' }],
      ]),
    },
    { title: 'Administration', items: me.global_admin ? ADMINISTRATION : [] },
  ]
  return groups.filter(({ items }) => items.length)
}

function productItems(me: Schemas['Principal'], { slug, section }: ActiveProduct) {
  const own = slug !== UNASSIGNED
  const root = `/p/${slug}`
  return allowed([
    [true, { to: root, text: 'Apps', icon: 'app', active: section === 'apps' }],
    [true, { to: `${root}/environments`, text: 'Environments', icon: 'layers', active: section === 'environments' }],
    [own, { to: `${root}/team`, text: 'Team', icon: 'team', active: section === 'team' }],
    [own && can(me, 'operator', { product: slug }), { to: `${root}/new`, text: 'Add an app', icon: 'add', active: section === 'new' }],
  ])
}

/** The product of the current page, also where the address does not name it. */
function useActiveProduct(): ActiveProduct | undefined {
  const [area, first, kind, name] = useLocation().pathname.split('/').slice(1)
  const products = useQuery(queries.products).data?.items
  const stacks = useQuery(queries.inventory).data?.items
  const deployment = useQuery({ ...queries.deployment(first), enabled: area === 'deployments' && !!first }).data
  const slugs: Record<string, string | undefined> = {
    p: first,
    deployments: deployment?.product,
    n: kind === 's' ? stacks?.find((stack) => stack.namespace === first && stack.slug === name)?.product : undefined,
  }
  const product = products?.find(({ slug }) => slug === slugs[area])
  if (!product) return undefined
  const sections: Record<string, ActiveProduct['section']> = { environments: 'environments', e: 'environments', team: 'team', new: 'new' }
  return { slug: product.slug, name: productName(product), section: (area === 'p' && sections[kind]) || 'apps' }
}

/** How many releases and access requests wait for this person. */
function useWaiting() {
  const me = useSession()
  const deployments = useQuery(queries.currentDeployments).data?.items ?? []
  const grants = useQuery(queries.grants).data?.items ?? []
  const releases = deployments.filter((it) => it.status === 'pending_approval' && it.requested_by !== me.id && can(me, 'admin', it))
  const requests = grants.filter((it) => it.status === 'requested' && it.requester !== me.id && decidesAccess(me, it))
  return releases.length + requests.length
}

/** The menu of the signed-in person on the current page. */
export const useNavGroups = () => navGroups(useSession(), useWaiting(), useActiveProduct())

function Links({ groups, onGo }: { groups: NavGroup[]; onGo?: () => void }) {
  const { pathname } = useLocation()
  return (
    <nav aria-label="Main">
      {groups.map(({ title, items }) => (
        <Fragment key={title ?? ''}>
          {title && (
            <ListSubheader component="div" disableSticky sx={{ lineHeight: 2.5, overflowWrap: 'anywhere', bgcolor: 'transparent' }}>
              {title}
            </ListSubheader>
          )}
          <List dense aria-label={title} sx={{ pt: title ? 0 : 1 }}>
            {items.map(({ to, text, icon, count, active = pathname === to }) => (
              <ListItem key={to} disablePadding>
                <ListItemButton href={to} selected={active} aria-current={active ? 'page' : undefined} onClick={onGo}>
                  <ListItemIcon sx={{ minWidth: 36, color: active ? 'primary.main' : undefined }}>
                    <Icon name={icon} />
                  </ListItemIcon>
                  <ListItemText primary={text} />
                  {!!count && (
                    <Chip
                      color="primary"
                      label={
                        <>
                          {count}
                          <Hidden> waiting</Hidden>
                        </>
                      }
                    />
                  )}
                </ListItemButton>
              </ListItem>
            ))}
          </List>
        </Fragment>
      ))}
    </nav>
  )
}

const WIDTH = 224

/** The menu next to the page, on wide screens. */
export const SideNav = ({ groups }: { groups: NavGroup[] }) => (
  <Drawer
    variant="permanent"
    sx={{ display: { xs: 'none', lg: 'block' }, width: WIDTH, flexShrink: 0 }}
    slotProps={{ paper: { sx: { width: WIDTH, top: 48, height: 'calc(100dvh - 48px)', bgcolor: 'background.default' } } }}
  >
    <Links groups={groups} />
  </Drawer>
)

/** The same menu behind a button, on narrow screens. */
export function NavButton({ groups }: { groups: NavGroup[] }) {
  const [open, setOpen] = useState(false)
  const close = () => setOpen(false)
  const waiting = groups.some(({ items }) => items.some(({ count }) => count))
  return (
    <>
      <IconButton
        color="inherit"
        edge="start"
        aria-label={waiting ? 'Open menu, something is waiting for you' : 'Open menu'}
        onClick={() => setOpen(true)}
        sx={{ display: { lg: 'none' } }}
      >
        <Badge color="warning" variant="dot" invisible={!waiting}>
          <Icon name="menu" />
        </Badge>
      </IconButton>
      <Drawer open={open} onClose={close} sx={{ display: { lg: 'none' } }} slotProps={{ paper: { 'aria-label': 'Menu', sx: { width: 256 } } }}>
        <Links groups={groups} onGo={close} />
      </Drawer>
    </>
  )
}
