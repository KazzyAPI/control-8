import type { Problem, Schemas } from '../api/client'
import type { EventType, ServerEvent } from '../events/dispatch'
import { application, environment, git, policy, principal, product, repository, signInOptions, stack, target } from './fixtures'

type Named = { namespace: string; stack: string }

/** Everything the server knows. */
export type World = {
  signIn: Schemas['SignInOptions']
  me: Schemas['Principal']
  products: Schemas['Product'][]
  applications: Schemas['Asset'][]
  environments: Schemas['Environment'][]
  members: Schemas['ProductMember'][]
  users: Schemas['User'][]
  namespaces: Schemas['Namespace'][]
  stacks: Schemas['Stack'][]
  revisions: (Schemas['Revision'] & Named)[]
  /** The unified diff that every comparison of two revisions answers with. */
  diff: string
  deployments: Schemas['Deployment'][]
  grants: Schemas['AccessGrant'][]
  targets: Schemas['Target'][]
  repository: Schemas['GitStatus']
  policy: Schemas['PolicyRules']
  bindings: Schemas['RoleBinding'][]
  tokens: Schemas['Token'][]
  audit: Schemas['AuditEvent'][]
}

const NO_COUNTS = { applications: 0, stacks: 0, prod: 0, non_prod: 0, unhealthy: 0, open_findings: 0, active_grants: 0 }

/** One product with one app from Git: live in development, and ready to be released to production without a safety net. */
const shop = (): World => ({
  signIn: signInOptions(),
  me: principal(),
  products: [product(), product({ id: 'p0', slug: 'unassigned', name: 'Unassigned', builtin: true, approver_group: null, counts: NO_COUNTS })],
  applications: [application({ git_path: 'apps/shop/cart' })],
  environments: [environment(), environment({ id: 'e2', name: 'prod', namespace: 'shop-prod', tier: 'prod', effective_tier: 'prod' })],
  members: [],
  users: [],
  namespaces: [],
  stacks: [
    stack({ id: 'a', product: 'shop', asset: 'cart', slug: 'cart', environment: 'dev', namespace: 'shop-dev', environment_tier: 'non-prod', release_mode: null, git: git() }),
    stack({
      id: 'b',
      product: 'shop',
      asset: 'cart',
      slug: 'cart',
      environment: 'prod',
      namespace: 'shop-prod',
      safety_profile: 'as_is',
      git: git({ status: 'waiting', revision: 2 }),
    }),
  ],
  revisions: [],
  diff: '',
  deployments: [],
  grants: [],
  targets: [target()],
  repository: repository(),
  policy: policy(),
  bindings: [],
  tokens: [],
  audit: [],
})

const list = <T>(items: T[]) => ({ items, next_cursor: null })
const ofStack = <T extends { namespace: string; stack: string }>(items: T[], ns: string, slug: string) =>
  items.filter((item) => item.namespace === ns && item.stack === slug)

/** What each address answers. A handler that finds nothing makes it a 404. */
const READS: [path: RegExp, answer: (world: World, ...params: string[]) => unknown][] = [
  [/^\/sign-in$/, ({ signIn }) => signIn],
  [/^\/me$/, ({ me }) => me],
  [/^\/products$/, ({ products }) => list(products)],
  [/^\/products\/([^/]+)\/applications$/, ({ applications }, slug) => list(applications.filter((app) => app.product === slug))],
  [/^\/products\/([^/]+)\/environments$/, ({ environments }, slug) => list(environments.filter((it) => it.product === slug))],
  [/^\/products\/([^/]+)\/members$/, ({ members }) => list(members)],
  [/^\/users$/, ({ users }) => list(users)],
  [/^\/namespaces$/, ({ namespaces }) => list(namespaces)],
  [/^\/namespaces\/([^/]+)$/, ({ namespaces }, ns) => namespaces.find(({ slug }) => slug === ns)],
  [/^\/namespaces\/([^/]+)\/assets$/, ({ applications }, ns) => list(applications.filter((app) => app.namespace === ns))],
  [/^\/namespaces\/([^/]+)\/assets\/([^/]+)$/, ({ applications }, ns, slug) => applications.find((app) => app.namespace === ns && app.slug === slug)],
  [/^\/namespaces\/([^/]+)\/policy\/effective$/, (world) => world.policy],
  [/^\/namespaces\/([^/]+)\/stacks\/([^/]+)$/, ({ stacks }, ns, slug) => stacks.find((it) => it.namespace === ns && it.slug === slug)],
  [/^\/namespaces\/([^/]+)\/stacks\/([^/]+)\/revisions$/, ({ revisions }, ns, slug) => list(ofStack(revisions, ns, slug))],
  [/^\/namespaces\/([^/]+)\/stacks\/([^/]+)\/revisions\/(\d+)$/, ({ revisions }, ns, slug, n) => ofStack(revisions, ns, slug).find(({ number }) => number === Number(n))],
  [/^\/namespaces\/([^/]+)\/stacks\/([^/]+)\/revisions\/\d+\/diff$/, ({ diff }) => diff],
  [/^\/namespaces\/([^/]+)\/stacks\/([^/]+)\/deployments$/, ({ deployments }, ns, slug) => list(ofStack(deployments, ns, slug))],
  [/^\/inventory$/, ({ stacks }) => list(stacks)],
  [/^\/deployments$/, ({ deployments }) => list(deployments)],
  [/^\/deployments\/([^/]+)$/, ({ deployments }, id) => deployments.find((it) => it.id === id)],
  [/^\/access-grants$/, ({ grants }) => list(grants)],
  [/^\/targets$/, ({ targets }) => list(targets)],
  [/^\/gitops$/, (world) => world.repository],
  [/^\/policies\/global$/, (world) => world.policy],
  [/^\/role-bindings$/, ({ bindings }) => list(bindings)],
  [/^\/tokens$/, ({ tokens }) => list(tokens)],
  [/^\/audit$/, ({ audit }) => list(audit)],
]

/** A change that the UI asked for. */
export type Sent = { method: string; path: string; body: unknown; csrf: string | null }

/** What the server says to a change. */
export type Reply = { status: number; body?: unknown }

/** Decides about a change, and may change the world with it. */
export type Decide = (sent: Sent, world: World) => Reply

/** A refusal, the way the API writes one (API-003). */
export const refusal = (status: number, problem: Problem): Reply => ({ status, body: { type: 'about:blank', title: 'Refused', detail: '', status, ...problem } })

const respond = ({ status, body }: Reply) => {
  const type = typeof body === 'string' ? 'text/x-diff' : status < 400 ? 'application/json' : 'application/problem+json'
  const text = typeof body === 'string' ? body : JSON.stringify(body)
  return new Response(status === 204 ? null : text, { status, headers: { 'content-type': type } })
}

/** The API as far as the UI needs it: it answers from a world, remembers every change, and sends events. */
export class FakeServer {
  readonly world: World
  readonly sent: Sent[] = []
  private readonly decide: Decide

  constructor(part: Partial<World> = {}, decide: Decide = ({ method, path }) => refusal(500, { detail: `unexpected ${method} ${path}` })) {
    this.world = { ...shop(), ...part }
    this.decide = decide
  }

  async answer(request: Request): Promise<Response> {
    const path = decodeURIComponent(new URL(request.url).pathname).replace('/api/v1', '')
    if (request.method !== 'GET') {
      const text = await request.text()
      const sent: Sent = { method: request.method, path, body: text ? JSON.parse(text) : undefined, csrf: request.headers.get('X-CSRF-Token') }
      this.sent.push(sent)
      return respond(this.decide(sent, this.world))
    }
    for (const [pattern, read] of READS) {
      const match = pattern.exec(path)
      const body = match && read(this.world, ...match.slice(1))
      if (body !== null && body !== undefined) return respond({ status: 200, body })
    }
    return respond(refusal(404, { code: 'not_found' }))
  }

  /** Sends an event to every open stream, the way the server does after a change. */
  emit<K extends EventType>(type: K, data: ServerEvent<K>['data'], ns: string | null = null) {
    const message = JSON.stringify({ type, at: new Date().toISOString(), namespace: ns, data })
    FakeStream.open.forEach((stream) => stream.dispatchEvent(new MessageEvent(type, { data: message })))
  }
}

/** The event stream of a browser, opened as soon as somebody listens. */
export class FakeStream extends EventTarget {
  static readonly CLOSED = 2
  static readonly open = new Set<FakeStream>()
  readonly url: string
  readyState = 1
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null

  constructor(url: string) {
    super()
    this.url = url
    FakeStream.open.add(this)
    queueMicrotask(() => this.onopen?.())
  }

  close() {
    this.readyState = FakeStream.CLOSED
    FakeStream.open.delete(this)
  }

  /** Loses the connection. The browser tries again by itself unless `forGood`. */
  drop(forGood = false) {
    if (forGood) this.close()
    this.onerror?.()
  }
}
