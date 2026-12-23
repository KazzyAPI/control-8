import type { Schemas } from './client'
import { ApiError, unwrap, api, everyPage } from './client'
import * as commands from './commands'
import type { StackRef } from './queries'
import { imageName, imageRefs, imageTag, withVersion } from '../domain/images'
import { appManifest } from '../domain/manifests'

type Tier = Schemas['EnvironmentTier']

/** A place for apps: an environment in a namespace, which Control 8 may not know yet. */
export type NewPlace = { name: string; tier: Tier; target: string; namespace: string; approvers: string }

/** Creates an environment and the namespace it is in. A second try after a failure continues where the first one stopped. */
export async function createPlace(product: string, { name, tier, target, namespace, approvers }: NewPlace) {
  const { items } = await everyPage((query) => api.GET('/namespaces', { params: { query } }))
  if (!items.some(({ slug }) => slug === namespace)) {
    await commands.createNamespace({
      slug: namespace,
      display_name: namespace,
      environment_tier: tier,
      ...(tier === 'prod' && { approver_group: approvers.trim() }),
    })
  }
  return commands.createEnvironment(product, { name, tier, target, namespace, ...(tier === 'prod' && { confirm_prod: product }) })
}

type FirstProduct = { slug: string; name: string; target: string; approvers: string; prod: boolean }

/** Creates a product with a development environment, and a production one if wanted. What exists already is kept (SET-002). */
export async function createProductWithPlaces({ slug, name, target, approvers, prod }: FirstProduct) {
  const products = await everyPage((query) => api.GET('/products', { params: { query } }))
  if (!products.items.some((product) => product.slug === slug)) {
    await commands.createProduct({ slug, name: name.trim(), approver_group: approvers.trim() })
  }
  const { items } = await unwrap(api.GET('/products/{product}/environments', { params: { path: { product: slug } } }))
  const wanted: Pick<NewPlace, 'name' | 'tier'>[] = [{ name: 'dev', tier: 'non-prod' }, ...(prod ? [{ name: 'prod', tier: 'prod' } as const] : [])]
  for (const place of wanted.filter(({ name }) => !items.some((environment) => environment.name === name))) {
    await createPlace(slug, { ...place, target, namespace: `${slug}-${place.name}`, approvers })
  }
  return slug
}

/** What to deploy: a revision of a stack. */
export type Release = {
  stack: StackRef & { environment_tier: Tier }
  revision: Pick<Schemas['Revision'], 'number' | 'safety_profile'>
}

/** Where an app gets its first version. */
export type FirstVersion = { app: string; image: string } & ({ product: string; environment: string } | { namespace: string; target: string })

/** Gives an app a place and writes its first revision, a plain Deployment of the image. */
export async function prepareFirstVersion({ app, image, ...place }: FirstVersion): Promise<Release> {
  const stack = await ('environment' in place
    ? commands.placeApplication(place.product, app, place.environment)
    : commands.createStack(place.namespace, { slug: app, asset: app, target: place.target }))
  const revision = await commands.createRevision(stack, { safety_profile: 'managed_rollout', manifests: appManifest(app, image) })
  return { stack, revision }
}

/** The revision that has a version already, or a new one in which only the version changes. `revisions` come newest first. */
export async function prepareVersion(stack: Schemas['Stack'], revisions: Schemas['Revision'][], image: string, version: string): Promise<Release> {
  const has = ({ manifests_input: manifest }: Schemas['Revision']) =>
    imageRefs(manifest ?? '').some((ref) => imageName(ref) === image && imageTag(ref) === version)
  const known = revisions.find(has)
  if (known) return { stack, revision: known }
  const newest = revisions.at(0)
  const manifests = newest?.manifests_input ? withVersion(newest.manifests_input, image, version) : appManifest(stack.slug, `${image}:${version}`)
  if (!manifests) throw new ApiError({ title: `The last revision does not use ${image}`, detail: 'Create a new revision instead.' })
  const revision = await commands.createRevision(stack, {
    safety_profile: newest?.safety_profile ?? 'managed_rollout',
    manifests,
    ...(newest && { base_revision: newest.number, database_services: newest.database_services }),
  })
  return { stack, revision }
}
