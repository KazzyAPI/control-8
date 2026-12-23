import { useQueryClient, type QueryKey } from '@tanstack/react-query'
import { useCallback, useContext } from 'react'
import { useNavigate } from 'react-router'
import { ApiError, type Problem } from '../api/client'
import { useToast } from '../components/ui/Toast'
import { requestAccessPath } from '../domain/access'
import { BlockedContext, type AskException } from './blocked'

type Options<T> = {
  /** Shown once the request worked. */
  done?: string
  /** What to read again afterwards. */
  refresh?: QueryKey[]
  /** What to do with the answer. When that is another change, its outcome counts as well. */
  next?: (answer: T) => unknown
  /** Lets somebody ask for an exception when known vulnerabilities block the release. */
  ask?: AskException
}

const sentence = ({ title = 'Error', detail, code }: Problem) => `${title}${detail ? `: ${detail}` : ''}${code ? ` (${code})` : ''}`

/**
 * What every change has in common: it says when it worked and why it did not, and tells the caller which of the two it was. A release
 * that the checks refused opens the findings, and one that needs access leads to the form for it.
 */
export function useAct() {
  const { toast } = useToast()
  const showBlocked = useContext(BlockedContext)
  const navigate = useNavigate()
  const client = useQueryClient()
  return useCallback(
    async <T>(request: Promise<T>, { done, refresh = [], next, ask }: Options<T> = {}): Promise<boolean> => {
      try {
        const answer = await request
        if (done) toast(done)
        for (const queryKey of refresh) void client.invalidateQueries({ queryKey })
        return (await next?.(answer)) !== false
      } catch (error) {
        const problem: Problem = error instanceof ApiError ? error.problem : { title: String(error) }
        if (problem.checks) {
          showBlocked({ problem, ask })
          return false
        }
        toast(sentence(problem), 'error')
        if (problem.code === 'grant_required' && problem.scope) void navigate(requestAccessPath(problem.scope))
        return false
      }
    },
    [toast, showBlocked, navigate, client],
  )
}
