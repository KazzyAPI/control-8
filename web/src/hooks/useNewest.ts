import { useQuery } from '@tanstack/react-query'
import { useCallback, useMemo } from 'react'
import * as queries from '../api/queries'

/** Finds the newest deployment of a stack. One request answers for every stack (API-010). */
export function useNewest() {
  const { data } = useQuery(queries.currentDeployments)
  const newest = useMemo(
    () => new Map(data?.items.toReversed().map((deployment) => [`${deployment.namespace}/${deployment.stack}`, deployment])),
    [data],
  )
  return useCallback((at: queries.StackRef) => newest.get(`${at.namespace}/${at.slug}`), [newest])
}
