import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import * as queries from '../api/queries'
import { prodAccess, type Destination } from '../domain/access'
import { millisecondsUntil } from '../domain/time'
import { useSession } from './useSession'

/** Whether the person may release to a place right now. It changes by itself when a grant starts or ends (UI-016). */
export function useProdAccess(to: Destination) {
  const me = useSession()
  const { data } = useQuery({ ...queries.grants, enabled: to.environment_tier === 'prod' && !to.automatic })
  const [now, setNow] = useState(Date.now)
  const access = prodAccess(me, data?.items ?? [], to, now)
  const end = access.grant?.expires_at
  useEffect(() => {
    if (!end) return
    const timer = setTimeout(() => setNow(Date.now()), millisecondsUntil(end, Date.now()))
    return () => clearTimeout(timer)
  }, [end])
  return { ...access, allowed: access.state !== 'none' && access.state !== 'pending' }
}
