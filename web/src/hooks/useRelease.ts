import { useCallback } from 'react'
import { useNavigate } from 'react-router'
import { deploy } from '../api/commands'
import type { Release } from '../api/workflows'
import { useAct } from './useAct'

/**
 * Asks to deploy a revision and opens the page of that deployment. The request repeats the safety profile and the tier, so that nobody
 * deploys something else than they saw (API-004). The reason is optional and goes into the audit log. When known vulnerabilities block
 * the release, the person can ask for an exception.
 */
export function useRelease() {
  const act = useAct()
  const navigate = useNavigate()
  return useCallback(
    ({ stack, revision }: Release, reason = '') => {
      const body = {
        revision: revision.number,
        confirm_safety_profile: revision.safety_profile,
        confirm_environment_tier: stack.environment_tier,
        ...(reason && { reason }),
      }
      return act(deploy(stack, body), {
        done: 'Release requested',
        refresh: [['deployments', stack.namespace, stack.slug], ['current-deployments'], ['inventory']],
        next: ({ id }) => navigate(`/deployments/${id}`),
        ask: (scan_exception) => deploy(stack, { ...body, scan_exception }),
      })
    },
    [act, navigate],
  )
}
