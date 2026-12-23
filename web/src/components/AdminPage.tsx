import type { ReactNode } from 'react'
import { useSession } from '../hooks/useSession'
import { Notice, Page } from './ui'

/** A page for global admins. The content is only built for them, so nobody else asks the server for it. */
export function AdminPage({ title, subtitle, children }: { title: string; subtitle: string; children: () => ReactNode }) {
  if (!useSession().global_admin) {
    return (
      <Page title={title}>
        <Notice tone="warning">Only a global admin can view this page.</Notice>
      </Page>
    )
  }
  return (
    <Page title={title} subtitle={subtitle}>
      {children()}
    </Page>
  )
}
