import { keepPreviousData, queryOptions } from '@tanstack/react-query'
import { api, ApiError, everyPage, setCsrfToken, unwrap, type Schemas } from './client'

/** Names a stack in the API: its namespace and its own name. */
export type StackRef = Pick<Schemas['Stack'], 'namespace' | 'slug'>

/** The path parameters of a stack. */
export const stackPath = ({ namespace, slug }: StackRef) => ({ ns: namespace, stack: slug })

/** Who is signed in. Without a session the whole page goes to the sign-in page (UI-002). */
export const me = queryOptions({
  queryKey: ['me'],
  queryFn: async () => {
    try {
      const principal = await unwrap(api.GET('/me'))
      setCsrfToken(principal.csrf_token)
      return principal
    } catch (error) {
      if (!(error instanceof ApiError) || error.problem.status !== 401) throw error
      window.location.assign('/login')
      return new Promise<never>(() => {})
    }
  },
})

/** How people sign in here. The sign-in page reads it before anybody is signed in (AUTH-009). */
export const signIn = queryOptions({ queryKey: ['sign-in'], queryFn: () => unwrap(api.GET('/sign-in')) })

/** Every stack the person can see. */
export const inventory = queryOptions({
  queryKey: ['inventory'],
  queryFn: () => everyPage((query) => api.GET('/inventory', { params: { query } })),
})

/** The newest deployment of each stack, and those that still wait for approval (API-010). */
export const currentDeployments = queryOptions({
  queryKey: ['current-deployments'],
  queryFn: () => everyPage((query) => api.GET('/deployments', { params: { query } })),
})

export const products = queryOptions({
  queryKey: ['products'],
  queryFn: () => everyPage((query) => api.GET('/products', { params: { query } })),
})

export const applications = (product: string) =>
  queryOptions({
    queryKey: ['applications', product],
    queryFn: () => everyPage((query) => api.GET('/products/{product}/applications', { params: { path: { product }, query } })),
  })

/** The environments of a product. The built-in product has none. */
export const environments = (product: string) =>
  queryOptions({
    queryKey: ['environments', product],
    queryFn: () => unwrap(api.GET('/products/{product}/environments', { params: { path: { product } } })),
  })

export const members = (product: string) =>
  queryOptions({
    queryKey: ['members', product],
    queryFn: () => unwrap(api.GET('/products/{product}/members', { params: { path: { product } } })),
  })

/** People whose name or address contains the text. */
export const users = (text: string) =>
  queryOptions({
    queryKey: ['users', text],
    queryFn: () => unwrap(api.GET('/users', { params: { query: { q: text, limit: 6 } } })),
  })

export const namespaces = queryOptions({
  queryKey: ['namespaces'],
  queryFn: () => everyPage((query) => api.GET('/namespaces', { params: { query } })),
})

export const namespace = (ns: string) =>
  queryOptions({
    queryKey: ['namespace', ns],
    queryFn: () => unwrap(api.GET('/namespaces/{ns}', { params: { path: { ns } } })),
  })

export const assets = (ns: string) =>
  queryOptions({
    queryKey: ['assets', ns],
    queryFn: () => everyPage((query) => api.GET('/namespaces/{ns}/assets', { params: { path: { ns }, query } })),
  })

export const asset = (ns: string, name: string) =>
  queryOptions({
    queryKey: ['asset', ns, name],
    queryFn: () => unwrap(api.GET('/namespaces/{ns}/assets/{asset}', { params: { path: { ns, asset: name } } })),
  })

export const stack = (at: StackRef) =>
  queryOptions({
    queryKey: ['stack', at.namespace, at.slug],
    queryFn: () => unwrap(api.GET('/namespaces/{ns}/stacks/{stack}', { params: { path: stackPath(at) } })),
  })

/** The newest revisions of a stack, without their text. */
export const revisions = (at: StackRef) =>
  queryOptions({
    queryKey: ['revisions', at.namespace, at.slug],
    queryFn: () => unwrap(api.GET('/namespaces/{ns}/stacks/{stack}/revisions', { params: { path: stackPath(at) } })),
  })

/** One revision with its manifests. */
export const revision = (at: StackRef, n: number) =>
  queryOptions({
    queryKey: ['revisions', at.namespace, at.slug, String(n)],
    queryFn: () => unwrap(api.GET('/namespaces/{ns}/stacks/{stack}/revisions/{n}', { params: { path: { ...stackPath(at), n } } })),
  })

/** What changed between two revisions, as a unified diff. */
export const revisionDiff = (at: StackRef, n: number, against: number) =>
  queryOptions({
    queryKey: ['revisions', at.namespace, at.slug, String(n), 'diff', against],
    queryFn: () =>
      unwrap(
        api.GET('/namespaces/{ns}/stacks/{stack}/revisions/{n}/diff', {
          params: { path: { ...stackPath(at), n }, query: { against } },
          parseAs: 'text',
        }),
      ),
  })

/** The newest deployments of one stack. */
export const deployments = (at: StackRef) =>
  queryOptions({
    queryKey: ['deployments', at.namespace, at.slug],
    queryFn: () => unwrap(api.GET('/namespaces/{ns}/stacks/{stack}/deployments', { params: { path: stackPath(at) } })),
  })

export const deployment = (id: string) =>
  queryOptions({
    queryKey: ['deployment', id],
    queryFn: () => unwrap(api.GET('/deployments/{id}', { params: { path: { id } } })),
  })

/** The output of a deployment. Events leave it out (AUTH-043), so it is read again for each status. */
export const deploymentOutput = (id: string, status: string) =>
  queryOptions({
    queryKey: ['deployment-output', id, status],
    queryFn: async () => (await unwrap(api.GET('/deployments/{id}', { params: { path: { id } } }))).output ?? '',
  })

/** The newest 200 grants the person can see: their own, and those they may decide. */
export const grants = queryOptions({
  queryKey: ['grants', 'all'],
  queryFn: () => unwrap(api.GET('/access-grants', { params: { query: { limit: 200 } } })),
})

export const targets = queryOptions({ queryKey: ['targets'], queryFn: () => unwrap(api.GET('/targets')) })

/** How the repository with the YAML of the apps is doing. */
export const gitops = queryOptions({ queryKey: ['gitops'], queryFn: () => unwrap(api.GET('/gitops')) })

export const globalPolicy = queryOptions({ queryKey: ['policy', 'global'], queryFn: () => unwrap(api.GET('/policies/global')) })

/** The rules that apply in a namespace: the global ones with its own on top. */
export const effectivePolicy = (ns: string) =>
  queryOptions({
    queryKey: ['policy', ns],
    queryFn: () => unwrap(api.GET('/namespaces/{ns}/policy/effective', { params: { path: { ns } } })),
  })

export const roleBindings = queryOptions({ queryKey: ['role-bindings'], queryFn: () => unwrap(api.GET('/role-bindings')) })

export const tokens = queryOptions({ queryKey: ['tokens'], queryFn: () => unwrap(api.GET('/tokens')) })

/** What an audit log is narrowed down to. An empty text means everything. */
export type AuditFilter = { namespace: string; action: string; actor_id: string; grant_id: string }

export const NO_FILTER: AuditFilter = { namespace: '', action: '', actor_id: '', grant_id: '' }

/** The newest audit events. The list on the screen stays until the one for a new filter is there. */
export const audit = ({ namespace, action, actor_id, grant_id }: AuditFilter) =>
  queryOptions({
    queryKey: ['audit', namespace, action, actor_id, grant_id],
    queryFn: () => {
      const wanted = Object.entries({ namespace, action, actor_id, grant_id }).filter(([, value]) => value)
      return unwrap(api.GET('/audit', { params: { query: { ...Object.fromEntries(wanted), limit: 200 } } }))
    },
    placeholderData: keepPreviousData,
  })

/** The newest sign-ins with a company account. */
export const signIns = audit({ ...NO_FILTER, action: 'auth.login' })
