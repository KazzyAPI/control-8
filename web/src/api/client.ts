import createClient from 'openapi-fetch'
import type { components, paths } from './schema'

/** The types of the API contract, docs/specs/openapi.yaml. */
export type Schemas = components['schemas']

/** What the API says about a request it refused (API-003). */
export type Problem = Partial<Schemas['Problem']>

/** A request that was refused, or that got no proper answer. */
export class ApiError extends Error {
  readonly problem: Problem

  constructor(problem: Problem) {
    super(problem.detail || problem.title || `HTTP ${problem.status}`)
    this.problem = problem
  }
}

let csrfToken: string | null = null

/** Remembers the token that every change has to carry (UI-002). */
export function setCsrfToken(token: string | null) {
  csrfToken = token
}

/** The typed client of the API. Its address is absolute, because tests run without a page to resolve it against. */
export const api = createClient<paths>({ baseUrl: `${globalThis.location?.origin ?? ''}/api/v1` })

api.use({
  onRequest({ request }) {
    if (csrfToken && request.method !== 'GET') request.headers.set('X-CSRF-Token', csrfToken)
    return request
  },
})

type Answer<T> = { data?: T; error?: unknown; response: Response }

/** Gives the body of an answer, and turns a refusal into an ApiError. */
export async function unwrap<T>(request: Promise<Answer<T>>): Promise<T> {
  const { data, error, response } = await request
  if (response.ok) return data as T
  const problem: Problem = error && typeof error === 'object' ? error : { title: response.statusText || 'Request failed', code: 'http_error' }
  throw new ApiError({ ...problem, status: response.status })
}

/** A list as the API answers it; `next_cursor` leads to the next page (API-006). */
export type List<T> = { items: T[]; next_cursor: string | null }

/** The part of a list to read. */
export type PageQuery = { limit: number; cursor?: string }

const PAGE = 200

/** Reads a list to its end, page by page (API-006). */
export async function everyPage<T>(read: (query: PageQuery) => Promise<Answer<List<T>>>): Promise<List<T>> {
  const items: T[] = []
  let cursor: string | undefined
  do {
    const page = await unwrap(read({ limit: PAGE, cursor }))
    items.push(...page.items)
    cursor = page.next_cursor ?? undefined
  } while (cursor)
  return { items, next_cursor: null }
}
