import AppBar from '@mui/material/AppBar'
import Box from '@mui/material/Box'
import Button from '@mui/material/Button'
import Chip from '@mui/material/Chip'
import Link from '@mui/material/Link'
import Toolbar from '@mui/material/Toolbar'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef } from 'react'
import { Navigate, Route, Routes, useLocation } from 'react-router'
import * as queries from './api/queries'
import { BlockedProvider } from './components/Blocked'
import { BreakGlassBanner } from './components/BreakGlassBanner'
import { ErrorBoundary } from './components/ErrorBoundary'
import { NavButton, SideNav, useNavGroups } from './components/Nav'
import { ConnectionIndicator, SessionEnded, StaleBanner } from './components/StreamStatus'
import { ThemeSwitcher } from './components/ThemeSwitcher'
import { EmptyState, Hidden, Icon, Loading, Mark, Notice, Page, Tip, ToastProvider, useToast } from './components/ui'
import { UserMenu } from './components/UserMenu'
import { useEventStream } from './events/useEventStream'
import { useSession } from './hooks/useSession'
import { Application } from './screens/Application'
import { Approvals } from './screens/Approvals'
import { Asset } from './screens/Asset'
import { Audit } from './screens/Audit'
import { Clusters } from './screens/Clusters'
import { Deployment } from './screens/Deployment'
import { Environment } from './screens/Environment'
import { Environments } from './screens/Environments'
import { ActiveGrants, MyGrants } from './screens/Grants'
import { Login } from './screens/Login'
import { Namespace } from './screens/Namespace'
import { NewApp } from './screens/NewApp'
import { NewRevision } from './screens/NewRevision'
import { People } from './screens/People'
import { Policy } from './screens/Policy'
import { Product } from './screens/Product'
import { Products } from './screens/Products'
import { RequestAccess } from './screens/RequestAccess'
import { Revision } from './screens/Revision'
import { Setup } from './screens/Setup'
import { Stack } from './screens/Stack'
import { Team } from './screens/Team'

/** The sign-in page, and everything behind it. */
export const App = () => (
  <ToastProvider>
    <Routes>
      <Route path="/login" element={<Login />} />
      <Route path="*" element={<SignedIn />} />
    </Routes>
  </ToastProvider>
)

function SignedIn() {
  const { data: me, error } = useQuery(queries.me)
  if (me) {
    return (
      <BlockedProvider>
        <Shell />
      </BlockedProvider>
    )
  }
  return (
    <Box sx={{ p: 2 }}>
      {error ? (
        <Notice tone="error" role="alert">
          Could not load your session: {error.message}
        </Notice>
      ) : (
        <Loading />
      )}
    </Box>
  )
}

const BAR = 48

/** The bar and the menu around every page. */
function Shell() {
  const { connection, retry } = useEventStream()
  const groups = useNavGroups()
  const { pathname } = useLocation()
  const breakGlass = useSession().auth_method === 'break_glass'
  useGrantNews()
  return (
    <>
      <Button
        component="a"
        href="#main"
        variant="contained"
        color="inherit"
        sx={{ position: 'fixed', top: 8, left: 8, zIndex: 'tooltip', '&:not(:focus)': { transform: 'translateY(-200%)' } }}
      >
        Skip to content
      </Button>
      <AppBar position="sticky" elevation={0}>
        <Toolbar variant="dense" sx={{ gap: 1, minHeight: BAR, px: { xs: 1, sm: 2 } }}>
          <NavButton groups={groups} />
          <Link href="/" color="inherit" underline="none" sx={{ mr: 'auto' }}>
            <Mark plain />
          </Link>
          {breakGlass && (
            <Tip tip="Break-glass session. Every action is audited, and you cannot approve production access.">
              <Chip color="error" icon={<Icon name="warning" />} label={<Hidden below="sm">Break-glass session</Hidden>} tabIndex={0} />
            </Tip>
          )}
          <ConnectionIndicator connection={connection} />
          <ThemeSwitcher />
          <UserMenu />
        </Toolbar>
      </AppBar>
      <Box sx={{ display: 'flex' }}>
        <SideNav groups={groups} />
        <Box
          component="main"
          id="main"
          tabIndex={-1}
          sx={{ flex: 1, minWidth: 0, maxWidth: 1600, p: 2, outline: 'none', display: 'flex', flexDirection: 'column', gap: 1.5 }}
        >
          <StaleBanner connection={connection} onRetry={retry} />
          <BreakGlassBanner />
          <ErrorBoundary key={pathname}>
            <Pages />
          </ErrorBoundary>
        </Box>
      </Box>
      {connection.status === 'ended' && <SessionEnded />}
    </>
  )
}

/** Says when production access starts or ends, also to somebody who does not see the screen (UI-031). */
function useGrantNews() {
  const { say } = useToast()
  const active = useSession().active_grants.length
  const before = useRef(active)
  useEffect(() => {
    if (active !== before.current) say(active > before.current ? 'Prod access granted' : 'Prod access ended')
    before.current = active
  }, [active, say])
}

const moved = (to: string) => <Navigate to={to} replace />

const Pages = () => (
  <Routes>
    <Route path="/" element={<Products />} />
    <Route path="/p/:product" element={<Product />} />
    <Route path="/p/:product/new" element={<NewApp />} />
    <Route path="/p/:product/a/:app" element={<Application />} />
    <Route path="/p/:product/environments" element={<Environments />} />
    <Route path="/p/:product/e/:env" element={<Environment />} />
    <Route path="/p/:product/team" element={<Team />} />
    <Route path="/n/:ns" element={<Namespace />} />
    <Route path="/n/:ns/assets/:asset" element={<Asset />} />
    <Route path="/n/:ns/s/:stack" element={<Stack />} />
    <Route path="/n/:ns/s/:stack/revisions/new" element={<NewRevision />} />
    <Route path="/n/:ns/s/:stack/revisions/:n" element={<Revision />} />
    <Route path="/deployments/:id" element={<Deployment />} />
    <Route path="/approvals" element={<Approvals />} />
    <Route path="/access" element={<MyGrants />} />
    <Route path="/access/active" element={<ActiveGrants />} />
    <Route path="/access/request" element={<RequestAccess />} />
    <Route path="/setup" element={<Setup />} />
    <Route path="/audit" element={<Audit />} />
    <Route path="/admin/access" element={<People />} />
    <Route path="/admin/policy" element={<Policy />} />
    <Route path="/admin/targets" element={<Clusters />} />
    <Route path="/admin" element={moved('/setup')} />
    <Route path="/access/approvals" element={moved('/approvals')} />
    <Route path="/repository" element={moved('/')} />
    <Route path="/no-access" element={moved('/')} />
    <Route path="*" element={<NotFound />} />
  </Routes>
)

const NotFound = () => (
  <Page title="Not found">
    <EmptyState icon="search" action={<Button href="/">Back to products</Button>}>
      That page does not exist, or you do not have access to it.
    </EmptyState>
  </Page>
)
