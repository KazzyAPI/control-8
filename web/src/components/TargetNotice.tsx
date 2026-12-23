import { useQuery } from '@tanstack/react-query'
import * as queries from '../api/queries'
import { moment } from '../domain/time'
import { Notice } from './ui'

/** Says that a cluster cannot be reached, and how old what is on the screen is (UI-023). */
export function TargetNotice({ target }: { target: string }) {
  const cluster = useQuery(queries.targets).data?.items.find(({ name }) => name === target)
  if (!cluster || cluster.reachable !== false) return null
  return (
    <Notice tone="warning" title={`Cluster ${target} is unreachable`}>
      {cluster.last_seen_at && `Status as of ${moment(cluster.last_seen_at)}. `}Nothing can be changed there until it is back.
    </Notice>
  )
}
