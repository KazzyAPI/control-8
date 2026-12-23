import Button from '@mui/material/Button'
import { Component, type ReactNode } from 'react'
import { Notice, Page } from './ui'

/** Keeps a page that breaks from taking the menu with it. A new key starts it again. */
export class ErrorBoundary extends Component<{ children: ReactNode }, { broken: boolean }> {
  override state = { broken: false }

  static getDerivedStateFromError = () => ({ broken: true })

  override render() {
    if (!this.state.broken) return this.props.children
    return (
      <Page title="This page broke">
        <Notice tone="error" role="alert" action={<Button onClick={() => this.setState({ broken: false })}>Try again</Button>}>
          Something on this page went wrong. What runs in the cluster is not affected.
        </Notice>
      </Page>
    )
  }
}
