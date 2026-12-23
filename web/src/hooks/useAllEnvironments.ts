import { useQueries, useQuery } from '@tanstack/react-query'
import type { Schemas } from '../api/client'
import * as queries from '../api/queries'

/** An environment and the product it belongs to. */
export type PlacedEnvironment = { product: Schemas['Product']; environment: Schemas['Environment'] }

/** The environments of every product that the person sees, or undefined until they are all there. */
export function useAllEnvironments(): PlacedEnvironment[] | undefined {
  const products = useQuery(queries.products).data?.items.filter(({ builtin }) => !builtin)
  const lists = useQueries({ queries: (products ?? []).map(({ slug }) => queries.environments(slug)) })
  if (!products || lists.some(({ isPending }) => isPending)) return undefined
  return products.flatMap((product, index) => (lists[index].data?.items ?? []).map((environment) => ({ product, environment })))
}

/** The namespaces that are no environment of a product. */
export function useOutsideNamespaces() {
  const taken = new Set(useAllEnvironments()?.map(({ environment }) => environment.namespace))
  return useQuery({ ...queries.namespaces, select: ({ items }) => items.filter(({ slug }) => !taken.has(slug)) })
}
