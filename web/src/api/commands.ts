import { api, unwrap, type Schemas } from './client'
import { stackPath, type StackRef } from './queries'

const byId = (id: string) => ({ params: { path: { id } } })
const inProduct = (product: string) => ({ params: { path: { product } } })
const inNamespace = (ns: string) => ({ params: { path: { ns } } })
const ofStack = (at: StackRef) => ({ params: { path: stackPath(at) } })
const ofApp = (product: string, app: string) => ({ params: { path: { product, app } } })
const ofEnvironment = (product: string, env: string) => ({ params: { path: { product, env } } })
const ofMember = (product: string, user: string) => ({ params: { path: { product, user } } })

/** Saves a new revision of a stack. Nothing changes in the cluster until it is deployed. */
export const createRevision = (at: StackRef, body: Schemas['RevisionCreate']) =>
  unwrap(api.POST('/namespaces/{ns}/stacks/{stack}/revisions', { ...ofStack(at), body }))

/** Asks to deploy a revision. */
export const deploy = (at: StackRef, body: Schemas['DeploymentCreate']) =>
  unwrap(api.POST('/namespaces/{ns}/stacks/{stack}/deployments', { ...ofStack(at), body }))

export const approveDeployment = (id: string) => unwrap(api.POST('/deployments/{id}/approve', byId(id)))

export const rejectDeployment = (id: string, reason: string) =>
  unwrap(api.POST('/deployments/{id}/reject', { ...byId(id), body: { reason } }))

export const cancelDeployment = (id: string) => unwrap(api.POST('/deployments/{id}/cancel', byId(id)))

/** Asks for production access. */
export const requestGrant = (body: Schemas['AccessGrantCreate']) => unwrap(api.POST('/access-grants', { body }))

/** Gives access for at most the time that was asked for (GRT-025). */
export const approveGrant = (id: string, minutes: number, note: string) =>
  unwrap(api.POST('/access-grants/{id}/approve', { ...byId(id), body: { duration_minutes: minutes, ...(note && { note }) } }))

export const denyGrant = (id: string, note: string) => unwrap(api.POST('/access-grants/{id}/deny', { ...byId(id), body: { note } }))

/** Ends access early, or takes back a request. */
export const revokeGrant = (id: string, reason: string) =>
  unwrap(api.POST('/access-grants/{id}/revoke', { ...byId(id), body: { reason } }))

export const createProduct = (body: Schemas['ProductCreate']) => unwrap(api.POST('/products', { body }))

export const updateProduct = (product: string, body: Schemas['ProductUpdate']) =>
  unwrap(api.PATCH('/products/{product}', { ...inProduct(product), body }))

/** Adds somebody to a product, or changes their role in it. */
export const setMember = (product: string, user: string, role: Schemas['Role']) =>
  unwrap(api.PUT('/products/{product}/members/{user}', { ...ofMember(product, user), body: { role } }))

export const removeMember = (product: string, user: string) =>
  unwrap(api.DELETE('/products/{product}/members/{user}', ofMember(product, user)))

export const addOwner = (product: string, user: string) => unwrap(api.POST('/products/{product}/owners', { ...inProduct(product), body: { user } }))

export const removeOwner = (product: string, user: string) => unwrap(api.DELETE('/products/{product}/owners/{user}', ofMember(product, user)))

export const createNamespace = (body: Schemas['NamespaceCreate']) => unwrap(api.POST('/namespaces', { body }))

export const updateNamespace = (ns: string, body: Schemas['NamespaceUpdate']) => unwrap(api.PATCH('/namespaces/{ns}', { ...inNamespace(ns), body }))

/** Gives a role to a group of the sign-in provider. */
export const addRoleBinding = (body: Schemas['RoleBindingCreate']) => unwrap(api.POST('/role-bindings', { body }))

export const removeRoleBinding = (id: string) => unwrap(api.DELETE('/role-bindings/{id}', byId(id)))

/** Replaces the global rules. A rule that is left out goes back to its default. */
export const replaceGlobalPolicy = (body: Schemas['PolicyRulesInput']) => unwrap(api.PUT('/policies/global', { body }))

/** Creates an environment. Without a namespace the server makes a new one for it (D-168). */
export const createEnvironment = (product: string, body: Schemas['EnvironmentCreate']) =>
  unwrap(api.POST('/products/{product}/environments', { ...inProduct(product), body }))

export const updateEnvironment = (product: string, env: string, body: Schemas['EnvironmentUpdate']) =>
  unwrap(api.PATCH('/products/{product}/environments/{env}', { ...ofEnvironment(product, env), body }))

/** Removes an environment without apps. Its namespace stays in the cluster. */
export const removeEnvironment = (product: string, env: string) =>
  unwrap(api.DELETE('/products/{product}/environments/{env}', ofEnvironment(product, env)))

export const createApplication = (product: string, body: Schemas['AssetCreate']) =>
  unwrap(api.POST('/products/{product}/applications', { ...inProduct(product), body }))

/** Gives an app a place in an environment of its product. */
export const placeApplication = (product: string, app: string, environment: string) =>
  unwrap(api.POST('/products/{product}/applications/{app}/stacks', { ...ofApp(product, app), body: { environment } }))

/** Sets the version of an app whose YAML leaves it open (D-169). */
export const releaseVersion = (product: string, app: string, env: string, version: string) =>
  unwrap(api.PUT('/products/{product}/applications/{app}/environments/{env}/release', { params: { path: { product, app, env } }, body: { version } }))

export const createAsset = (ns: string, body: Schemas['AssetCreate']) => unwrap(api.POST('/namespaces/{ns}/assets', { ...inNamespace(ns), body }))

export const createStack = (ns: string, body: Schemas['StackCreate']) => unwrap(api.POST('/namespaces/{ns}/stacks', { ...inNamespace(ns), body }))

/** Asks for another version of one container. The name of the image stays (K8S-050). */
export const updateImage = (at: StackRef, body: Schemas['ImageUpdateCreate']) =>
  unwrap(api.POST('/namespaces/{ns}/stacks/{stack}/image-updates', { ...ofStack(at), body }))

/** Deletes a draft, which answers nothing, or asks to remove a stack from the cluster, which answers with a deployment. */
export const removeStack = (at: StackRef, reason: string, confirm_environment_tier: Schemas['EnvironmentTier']) =>
  unwrap(api.DELETE('/namespaces/{ns}/stacks/{stack}', { ...ofStack(at), body: { reason, confirm_environment_tier } }))
