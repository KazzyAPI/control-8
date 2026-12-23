import { useQueries } from '@tanstack/react-query'
import * as queries from '../api/queries'
import { newestFirst } from '../domain/state'

/** What was released to some stacks, newest first. */
export const useHistory = (stacks: queries.StackRef[]) =>
  useQueries({
    queries: stacks.map(queries.deployments),
    combine: (lists) => ({
      ready: lists.every(({ isPending }) => !isPending),
      deployments: lists.flatMap(({ data }) => data?.items ?? []).sort(newestFirst),
    }),
  })
