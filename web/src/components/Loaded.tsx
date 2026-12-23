import type { UseQueryResult } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { ApiError } from '../api/client'
import { Loading, Notice, Page } from './ui'

type LoadedProps<T> = {
  query: UseQueryResult<T>
  /** The whole page depends on it, so a failure needs a heading of its own. */
  page?: boolean
  children: (data: T) => ReactNode
}

/** Shows what a query read, a placeholder until it is there, or why it is not. */
export function Loaded<T>({ query: { data, error }, page, children }: LoadedProps<T>) {
  if (data !== undefined) return children(data)
  if (!error) return <Loading />
  const missing = error instanceof ApiError && error.problem.status === 404
  const notice = (
    <Notice tone="error" role="alert">
      {missing ? 'It does not exist, or you do not have access to it.' : `Could not load: ${error.message}`}
    </Notice>
  )
  return page ? <Page title={missing ? 'Not found' : 'Could not load'}>{notice}</Page> : notice
}
