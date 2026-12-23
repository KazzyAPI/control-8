import { useQuery } from '@tanstack/react-query'
import * as queries from '../api/queries'

/** Who is signed in. Screens are only shown once this is known. */
export function useSession() {
  const { data } = useQuery(queries.me)
  if (!data) throw new Error('Nobody is signed in')
  return data
}
